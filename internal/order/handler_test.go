package order

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"

	"gindemo/internal/middleware"
	"gindemo/internal/platform/token"
	"gindemo/internal/product"
	"gindemo/internal/user"
)

// --- 假的订单存储 ---

type fakeOrders struct {
	orders map[int64]*Order
	idem   map[string]int64 // "userID:key" -> order id
	nextID int64
}

func newFakeOrders() *fakeOrders {
	return &fakeOrders{orders: map[int64]*Order{}, idem: map[string]int64{}, nextID: 1}
}

func idemKey(userID int64, key string) string {
	return fmt.Sprintf("%d:%s", userID, key)
}

func (f *fakeOrders) Create(_ context.Context, userID int64, items []Item, key string) (*Order, error) {
	if userID == 999 {
		// 模拟外键失败被 repo 翻译成校验错误
		return nil, invalid("user_id", "用户不存在")
	}
	if key != "" {
		if _, exists := f.idem[idemKey(userID, key)]; exists {
			return nil, errDuplicateKey
		}
	}

	var total int64
	for _, it := range items {
		total += it.UnitPriceCents * int64(it.Quantity)
	}

	o := &Order{
		ID:         f.nextID,
		UserID:     userID,
		TotalCents: total,
		Status:     StatusCreated,
		Items:      items,
		CreatedAt:  time.Now(),
		UpdatedAt:  time.Now(),
	}
	f.nextID++
	f.orders[o.ID] = o
	if key != "" {
		f.idem[idemKey(userID, key)] = o.ID
	}
	return o, nil
}

func (f *fakeOrders) GetByIdempotencyKey(_ context.Context, userID int64, key string) (*Order, error) {
	id, ok := f.idem[idemKey(userID, key)]
	if !ok {
		return nil, ErrNotFound
	}
	o, ok := f.orders[id]
	if !ok {
		return nil, ErrNotFound
	}
	return o, nil
}

func (f *fakeOrders) UpdateStatus(_ context.Context, id int64, from, to string) (*Order, error) {
	o, ok := f.orders[id]
	if !ok {
		return nil, ErrNotFound
	}
	if o.Status != from {
		return nil, &StatusConflictError{Current: o.Status}
	}
	o.Status = to
	o.UpdatedAt = time.Now()
	return o, nil
}

func (f *fakeOrders) Get(_ context.Context, id int64) (*Order, error) {
	o, ok := f.orders[id]
	if !ok {
		return nil, ErrNotFound
	}
	return o, nil
}

func (f *fakeOrders) List(_ context.Context, filter ListFilter) ([]Order, int, error) {
	ids := make([]int64, 0, len(f.orders))
	for id := range f.orders {
		ids = append(ids, id)
	}
	sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })

	matched := make([]Order, 0, len(ids))
	for _, id := range ids {
		o := *f.orders[id]
		if filter.UserID != 0 && o.UserID != filter.UserID {
			continue
		}
		matched = append(matched, o)
	}

	if filter.Offset >= len(matched) {
		return []Order{}, len(matched), nil
	}
	end := filter.Offset + filter.Limit
	if end > len(matched) {
		end = len(matched)
	}
	return matched[filter.Offset:end], len(matched), nil
}

// --- 假的商品存储 ---

type fakeProducts struct {
	stock    map[int64]int
	price    map[int64]int64
	name     map[int64]string
	status   map[int64]string
	calls    []int64 // 记录扣库存的调用顺序，用来验证按 product_id 排序
	incCalls []int64 // 记录补库存的调用顺序
}

func newFakeProducts() *fakeProducts {
	return &fakeProducts{
		stock:  map[int64]int{1: 10, 2: 5, 3: 0},
		price:  map[int64]int64{1: 1000, 2: 500, 3: 100},
		name:   map[int64]string{1: "键盘", 2: "鼠标", 3: "显示器", 4: "下架品"},
		status: map[int64]string{1: product.StatusOnSale, 2: product.StatusOnSale, 3: product.StatusOnSale, 4: product.StatusOffShelf},
	}
}

func (f *fakeProducts) DecreaseStock(_ context.Context, id int64, qty int) (*product.Product, error) {
	f.calls = append(f.calls, id)

	name, ok := f.name[id]
	if !ok {
		return nil, product.ErrNotFound
	}
	if f.status[id] != product.StatusOnSale {
		return nil, fmt.Errorf("%w: %s", product.ErrOffShelf, name)
	}
	if f.stock[id] < qty {
		return nil, fmt.Errorf("%w: %s（剩余 %d，需要 %d）", product.ErrInsufficientStock, name, f.stock[id], qty)
	}

	f.stock[id] -= qty
	return &product.Product{
		ID:         id,
		Name:       name,
		PriceCents: f.price[id],
		Stock:      f.stock[id],
		Status:     product.StatusOnSale,
	}, nil
}

func (f *fakeProducts) IncreaseStock(_ context.Context, id int64, qty int) error {
	f.incCalls = append(f.incCalls, id)

	if _, ok := f.name[id]; !ok {
		return product.ErrNotFound
	}
	f.stock[id] += qty
	return nil
}

// --- 假的事务管理器：直接执行 fn，不模拟回滚 ---

type fakeTx struct {
	products *fakeProducts
	orders   *fakeOrders
}

func (t *fakeTx) InTx(ctx context.Context, fn func(ProductStore, Repoer) error) error {
	return fn(t.products, t.orders)
}

func newTestRouter(t *testing.T, orders *fakeOrders, products *fakeProducts) *gin.Engine {
	t.Helper()
	// 默认以管理员身份调用：原有用例覆盖的是业务规则，不受归属限制影响。
	return newTestRouterAs(t, 1, user.RoleAdmin, orders, products)
}

// newTestRouterAs 构造带登录身份的订单路由（模拟 RequireAuth 往上下文写 claims）。
func newTestRouterAs(t *testing.T, userID int64, role string, orders *fakeOrders, products *fakeProducts) *gin.Engine {
	t.Helper()
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.Use(func(c *gin.Context) {
		c.Set(middleware.CurrentUserKey, &token.Claims{UserID: userID, Role: role})
		c.Next()
	})
	svc := &Service{reads: orders, tx: &fakeTx{products: products, orders: orders}}
	NewHandler(svc).Register(r.Group("/api"))
	return r
}

func do(r *gin.Engine, method, path, body string) *httptest.ResponseRecorder {
	var req *http.Request
	if body == "" {
		req = httptest.NewRequest(method, path, nil)
	} else {
		req = httptest.NewRequest(method, path, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
	}
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	return w
}

// doWithHeader 和 do 一样，只是多带一个请求头（幂等键测试用）。
func doWithHeader(r *gin.Engine, method, path, body, header, value string) *httptest.ResponseRecorder {
	var req *http.Request
	if body == "" {
		req = httptest.NewRequest(method, path, nil)
	} else {
		req = httptest.NewRequest(method, path, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
	}
	req.Header.Set(header, value)

	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	return w
}

func TestCreateOrder(t *testing.T) {
	orders := newFakeOrders()
	products := newFakeProducts()
	r := newTestRouter(t, orders, products)

	// 故意把鼠标写在前面：服务端应该按 product_id 排序后再扣库存
	body := `{"user_id":1,"items":[{"product_id":2,"quantity":2},{"product_id":1,"quantity":1}]}`
	w := do(r, http.MethodPost, "/api/orders", body)

	if w.Code != http.StatusCreated {
		t.Fatalf("状态码 = %d, 期望 %d, body=%s", w.Code, http.StatusCreated, w.Body)
	}

	var got Order
	if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil {
		t.Fatalf("解析响应失败: %v", err)
	}
	if got.TotalCents != 2000 {
		t.Fatalf("总价 = %d, 期望 2000", got.TotalCents)
	}
	if len(got.Items) != 2 || got.Items[0].ProductID != 1 || got.Items[1].ProductID != 2 {
		t.Fatalf("明细应按 product_id 排序: %+v", got.Items)
	}
	if got.Items[0].ProductName != "键盘" || got.Items[0].UnitPriceCents != 1000 {
		t.Fatalf("商品快照不对: %+v", got.Items[0])
	}
	if products.stock[1] != 9 || products.stock[2] != 3 {
		t.Fatalf("库存扣减不对: %+v", products.stock)
	}
	if fmt.Sprint(products.calls) != "[1 2]" {
		t.Fatalf("扣库存顺序 = %v, 期望 [1 2]", products.calls)
	}
}

func TestCreateOrderEmptyItems(t *testing.T) {
	r := newTestRouter(t, newFakeOrders(), newFakeProducts())

	w := do(r, http.MethodPost, "/api/orders", `{"user_id":1,"items":[]}`)

	if w.Code != http.StatusBadRequest {
		t.Fatalf("状态码 = %d, 期望 %d, body=%s", w.Code, http.StatusBadRequest, w.Body)
	}
}

func TestCreateOrderZeroQuantity(t *testing.T) {
	r := newTestRouter(t, newFakeOrders(), newFakeProducts())

	w := do(r, http.MethodPost, "/api/orders", `{"user_id":1,"items":[{"product_id":1,"quantity":0}]}`)

	if w.Code != http.StatusBadRequest {
		t.Fatalf("状态码 = %d, 期望 %d, body=%s", w.Code, http.StatusBadRequest, w.Body)
	}
}

func TestCreateOrderDuplicateProduct(t *testing.T) {
	r := newTestRouter(t, newFakeOrders(), newFakeProducts())

	body := `{"user_id":1,"items":[{"product_id":1,"quantity":1},{"product_id":1,"quantity":2}]}`
	w := do(r, http.MethodPost, "/api/orders", body)

	if w.Code != http.StatusBadRequest {
		t.Fatalf("状态码 = %d, 期望 %d, body=%s", w.Code, http.StatusBadRequest, w.Body)
	}
}

func TestCreateOrderInsufficientStock(t *testing.T) {
	products := newFakeProducts()
	r := newTestRouter(t, newFakeOrders(), products)

	w := do(r, http.MethodPost, "/api/orders", `{"user_id":1,"items":[{"product_id":2,"quantity":6}]}`)

	if w.Code != http.StatusConflict {
		t.Fatalf("状态码 = %d, 期望 %d, body=%s", w.Code, http.StatusConflict, w.Body)
	}
	if products.stock[2] != 5 {
		t.Fatalf("库存不应被扣: %+v", products.stock)
	}
}

func TestCreateOrderOffShelf(t *testing.T) {
	r := newTestRouter(t, newFakeOrders(), newFakeProducts())

	w := do(r, http.MethodPost, "/api/orders", `{"user_id":1,"items":[{"product_id":4,"quantity":1}]}`)

	if w.Code != http.StatusConflict {
		t.Fatalf("状态码 = %d, 期望 %d, body=%s", w.Code, http.StatusConflict, w.Body)
	}
}

func TestCreateOrderProductNotFound(t *testing.T) {
	r := newTestRouter(t, newFakeOrders(), newFakeProducts())

	w := do(r, http.MethodPost, "/api/orders", `{"user_id":1,"items":[{"product_id":99,"quantity":1}]}`)

	if w.Code != http.StatusNotFound {
		t.Fatalf("状态码 = %d, 期望 %d, body=%s", w.Code, http.StatusNotFound, w.Body)
	}
}

func TestCreateOrderUserNotFound(t *testing.T) {
	r := newTestRouter(t, newFakeOrders(), newFakeProducts())

	w := do(r, http.MethodPost, "/api/orders", `{"user_id":999,"items":[{"product_id":1,"quantity":1}]}`)

	if w.Code != http.StatusBadRequest {
		t.Fatalf("状态码 = %d, 期望 %d, body=%s", w.Code, http.StatusBadRequest, w.Body)
	}

	var got struct {
		Field string `json:"field"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil {
		t.Fatalf("解析响应失败: %v", err)
	}
	if got.Field != "user_id" {
		t.Fatalf("field = %q, 期望 user_id", got.Field)
	}
}

func TestGetOrderNotFound(t *testing.T) {
	r := newTestRouter(t, newFakeOrders(), newFakeProducts())

	w := do(r, http.MethodGet, "/api/orders/99", "")

	if w.Code != http.StatusNotFound {
		t.Fatalf("状态码 = %d, 期望 %d, body=%s", w.Code, http.StatusNotFound, w.Body)
	}
}

func TestGetOrderWithItems(t *testing.T) {
	orders := newFakeOrders()
	if _, err := orders.Create(context.Background(), 1, []Item{
		{ProductID: 1, ProductName: "键盘", UnitPriceCents: 1000, Quantity: 2},
	}, ""); err != nil {
		t.Fatal(err)
	}
	r := newTestRouter(t, orders, newFakeProducts())

	w := do(r, http.MethodGet, "/api/orders/1", "")

	if w.Code != http.StatusOK {
		t.Fatalf("状态码 = %d, 期望 %d, body=%s", w.Code, http.StatusOK, w.Body)
	}

	var got Order
	if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil {
		t.Fatalf("解析响应失败: %v", err)
	}
	if len(got.Items) != 1 || got.Items[0].ProductID != 1 || got.TotalCents != 2000 {
		t.Fatalf("订单内容不对: %+v", got)
	}
}

func TestListOrdersFilterAndPagination(t *testing.T) {
	orders := newFakeOrders()
	ctx := context.Background()
	for _, userID := range []int64{1, 1, 2} {
		if _, err := orders.Create(ctx, userID, []Item{
			{ProductID: 1, ProductName: "键盘", UnitPriceCents: 1000, Quantity: 1},
		}, ""); err != nil {
			t.Fatal(err)
		}
	}
	r := newTestRouter(t, orders, newFakeProducts())

	w := do(r, http.MethodGet, "/api/orders?user_id=1&limit=1", "")

	if w.Code != http.StatusOK {
		t.Fatalf("状态码 = %d, 期望 %d, body=%s", w.Code, http.StatusOK, w.Body)
	}

	var page Page
	if err := json.Unmarshal(w.Body.Bytes(), &page); err != nil {
		t.Fatalf("解析响应失败: %v", err)
	}
	if page.Total != 2 || page.Count != 1 || page.Data[0].UserID != 1 {
		t.Fatalf("列表结果不对: %+v", page)
	}
}

func TestListOrdersInvalidSort(t *testing.T) {
	r := newTestRouter(t, newFakeOrders(), newFakeProducts())

	w := do(r, http.MethodGet, "/api/orders?sort=password", "")

	if w.Code != http.StatusBadRequest {
		t.Fatalf("状态码 = %d, 期望 %d, body=%s", w.Code, http.StatusBadRequest, w.Body)
	}
}

// --- 状态机 / 幂等键 ---

func createOrder(t *testing.T, r *gin.Engine, body string) *httptest.ResponseRecorder {
	t.Helper()
	return do(r, http.MethodPost, "/api/orders", body)
}

func TestPayOrder(t *testing.T) {
	r := newTestRouter(t, newFakeOrders(), newFakeProducts())

	if w := createOrder(t, r, `{"user_id":1,"items":[{"product_id":1,"quantity":1}]}`); w.Code != http.StatusCreated {
		t.Fatalf("下单状态码 = %d, body=%s", w.Code, w.Body)
	}

	w := do(r, http.MethodPost, "/api/orders/1/pay", "")
	if w.Code != http.StatusOK {
		t.Fatalf("状态码 = %d, 期望 %d, body=%s", w.Code, http.StatusOK, w.Body)
	}

	var got Order
	if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil {
		t.Fatalf("解析响应失败: %v", err)
	}
	if got.Status != StatusPaid {
		t.Fatalf("status = %q, 期望 %q", got.Status, StatusPaid)
	}
}

func TestPayOrderNotFound(t *testing.T) {
	r := newTestRouter(t, newFakeOrders(), newFakeProducts())

	w := do(r, http.MethodPost, "/api/orders/99/pay", "")

	if w.Code != http.StatusNotFound {
		t.Fatalf("状态码 = %d, 期望 %d, body=%s", w.Code, http.StatusNotFound, w.Body)
	}
}

func TestCancelOrderRestoresStock(t *testing.T) {
	orders := newFakeOrders()
	products := newFakeProducts()
	r := newTestRouter(t, orders, products)

	// 故意乱序提交，验证补库存也按 product_id 升序走
	w := createOrder(t, r, `{"user_id":1,"items":[{"product_id":2,"quantity":1},{"product_id":1,"quantity":2}]}`)
	if w.Code != http.StatusCreated {
		t.Fatalf("下单状态码 = %d, body=%s", w.Code, w.Body)
	}
	if products.stock[1] != 8 || products.stock[2] != 4 {
		t.Fatalf("下单后库存 = (%d, %d), 期望 (8, 4)", products.stock[1], products.stock[2])
	}

	w = do(r, http.MethodPost, "/api/orders/1/cancel", "")
	if w.Code != http.StatusOK {
		t.Fatalf("取消状态码 = %d, body=%s", w.Code, w.Body)
	}

	var got Order
	if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil {
		t.Fatalf("解析响应失败: %v", err)
	}
	if got.Status != StatusCancelled {
		t.Fatalf("status = %q, 期望 %q", got.Status, StatusCancelled)
	}
	if len(got.Items) != 2 {
		t.Fatalf("取消响应应带明细, 实际 %d 条", len(got.Items))
	}
	if products.stock[1] != 10 || products.stock[2] != 5 {
		t.Fatalf("取消后库存 = (%d, %d), 期望 (10, 5)", products.stock[1], products.stock[2])
	}
	if fmt.Sprint(products.incCalls) != "[1 2]" {
		t.Fatalf("补库存顺序 = %v, 期望 [1 2]", products.incCalls)
	}
}

func TestCancelOrderTwice(t *testing.T) {
	r := newTestRouter(t, newFakeOrders(), newFakeProducts())

	createOrder(t, r, `{"user_id":1,"items":[{"product_id":1,"quantity":1}]}`)
	if w := do(r, http.MethodPost, "/api/orders/1/cancel", ""); w.Code != http.StatusOK {
		t.Fatalf("第一次取消失败: %d %s", w.Code, w.Body)
	}

	w := do(r, http.MethodPost, "/api/orders/1/cancel", "")

	if w.Code != http.StatusConflict {
		t.Fatalf("状态码 = %d, 期望 %d, body=%s", w.Code, http.StatusConflict, w.Body)
	}
	if !strings.Contains(w.Body.String(), "订单状态不允许该操作") {
		t.Fatalf("错误提示不对: %s", w.Body)
	}
}

func TestCancelPaidOrderRejected(t *testing.T) {
	r := newTestRouter(t, newFakeOrders(), newFakeProducts())

	createOrder(t, r, `{"user_id":1,"items":[{"product_id":1,"quantity":1}]}`)
	if w := do(r, http.MethodPost, "/api/orders/1/pay", ""); w.Code != http.StatusOK {
		t.Fatalf("支付失败: %d %s", w.Code, w.Body)
	}

	w := do(r, http.MethodPost, "/api/orders/1/cancel", "")

	if w.Code != http.StatusConflict {
		t.Fatalf("状态码 = %d, 期望 %d, body=%s", w.Code, http.StatusConflict, w.Body)
	}
	// 已支付的单不能取消，库存不能再动
	if !strings.Contains(w.Body.String(), "paid") {
		t.Fatalf("错误里应带当前状态: %s", w.Body)
	}
}

func TestCreateOrderIdempotent(t *testing.T) {
	orders := newFakeOrders()
	products := newFakeProducts()
	r := newTestRouter(t, orders, products)

	body := `{"user_id":1,"items":[{"product_id":1,"quantity":2}]}`
	first := doWithHeader(r, http.MethodPost, "/api/orders", body, "Idempotency-Key", "req-abc")
	if first.Code != http.StatusCreated {
		t.Fatalf("第一次状态码 = %d, body=%s", first.Code, first.Body)
	}

	second := doWithHeader(r, http.MethodPost, "/api/orders", body, "Idempotency-Key", "req-abc")
	if second.Code != http.StatusOK {
		t.Fatalf("重放状态码 = %d, 期望 %d, body=%s", second.Code, http.StatusOK, second.Body)
	}
	if second.Header().Get("Idempotent-Replay") != "true" {
		t.Fatalf("缺少 Idempotent-Replay 响应头")
	}

	var a, b Order
	if err := json.Unmarshal(first.Body.Bytes(), &a); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(second.Body.Bytes(), &b); err != nil {
		t.Fatal(err)
	}
	if a.ID != b.ID {
		t.Fatalf("两次订单 id 不同: %d vs %d", a.ID, b.ID)
	}
	if products.stock[1] != 8 {
		t.Fatalf("库存 = %d, 期望只扣一次 (8)", products.stock[1])
	}
	if len(products.calls) != 1 {
		t.Fatalf("扣库存次数 = %d, 期望 1", len(products.calls))
	}
	if len(orders.orders) != 1 {
		t.Fatalf("订单数 = %d, 期望 1", len(orders.orders))
	}
}

func TestCreateOrderIdempotencyKeyPerUser(t *testing.T) {
	r := newTestRouter(t, newFakeOrders(), newFakeProducts())

	one := doWithHeader(r, http.MethodPost, "/api/orders",
		`{"user_id":1,"items":[{"product_id":1,"quantity":1}]}`, "Idempotency-Key", "shared-key")
	if one.Code != http.StatusCreated {
		t.Fatalf("用户 1 下单失败: %d %s", one.Code, one.Body)
	}

	two := doWithHeader(r, http.MethodPost, "/api/orders",
		`{"user_id":2,"items":[{"product_id":1,"quantity":1}]}`, "Idempotency-Key", "shared-key")
	if two.Code != http.StatusCreated {
		t.Fatalf("同 key 不同用户应该各自建单, 实际 %d %s", two.Code, two.Body)
	}

	var a, b Order
	_ = json.Unmarshal(one.Body.Bytes(), &a)
	_ = json.Unmarshal(two.Body.Bytes(), &b)
	if a.ID == b.ID {
		t.Fatalf("不同用户的订单不应相同: %d", a.ID)
	}
}

func TestCreateOrderIdempotencyKeyTooLong(t *testing.T) {
	r := newTestRouter(t, newFakeOrders(), newFakeProducts())

	w := doWithHeader(r, http.MethodPost, "/api/orders",
		`{"user_id":1,"items":[{"product_id":1,"quantity":1}]}`,
		"Idempotency-Key", strings.Repeat("k", maxIdempotencyKeyLen+1))

	if w.Code != http.StatusBadRequest {
		t.Fatalf("状态码 = %d, 期望 %d, body=%s", w.Code, http.StatusBadRequest, w.Body)
	}
	if !strings.Contains(w.Body.String(), "idempotency_key") {
		t.Fatalf("错误里应带字段名: %s", w.Body)
	}
}

// --- 订单归属校验：普通用户只能操作自己的订单，管理员不受限 ---

func seedOrderForTest(t *testing.T, orders *fakeOrders, userID int64) *Order {
	t.Helper()
	o, err := orders.Create(context.Background(), userID, []Item{
		{ProductID: 1, ProductName: "键盘", UnitPriceCents: 1000, Quantity: 1},
	}, "")
	if err != nil {
		t.Fatalf("准备订单失败: %v", err)
	}
	return o
}

// 普通用户下单时，请求体里的 user_id 不可信，必须以 token 里的身份为准；
// 不传 user_id 也能正常给自己下单。
func TestNonAdminCreateOrderUsesTokenUser(t *testing.T) {
	orders := newFakeOrders()
	r := newTestRouterAs(t, 2, user.RoleUser, orders, newFakeProducts())

	w := do(r, http.MethodPost, "/api/orders", `{"user_id":1,"items":[{"product_id":1,"quantity":1}]}`)
	if w.Code != http.StatusCreated {
		t.Fatalf("状态码 = %d, 期望 %d, body=%s", w.Code, http.StatusCreated, w.Body)
	}

	var got Order
	if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil {
		t.Fatalf("解析响应失败: %v", err)
	}
	if got.UserID != 2 {
		t.Fatalf("订单归属 = %d, 期望 token 里的用户 2", got.UserID)
	}

	w = do(r, http.MethodPost, "/api/orders", `{"items":[{"product_id":1,"quantity":1}]}`)
	if w.Code != http.StatusCreated {
		t.Fatalf("不传 user_id 给自己下单应成功: 状态码 = %d, body=%s", w.Code, w.Body)
	}
}

// 普通用户的列表被强制限定为本人订单，传别人的 user_id 也不生效。
func TestNonAdminListOrdersIsScopedToSelf(t *testing.T) {
	orders := newFakeOrders()
	ctx := context.Background()
	for _, userID := range []int64{1, 1, 2} {
		if _, err := orders.Create(ctx, userID, []Item{
			{ProductID: 1, ProductName: "键盘", UnitPriceCents: 1000, Quantity: 1},
		}, ""); err != nil {
			t.Fatal(err)
		}
	}
	r := newTestRouterAs(t, 1, user.RoleUser, orders, newFakeProducts())

	w := do(r, http.MethodGet, "/api/orders?user_id=2", "")
	if w.Code != http.StatusOK {
		t.Fatalf("状态码 = %d, 期望 %d, body=%s", w.Code, http.StatusOK, w.Body)
	}

	var page Page
	if err := json.Unmarshal(w.Body.Bytes(), &page); err != nil {
		t.Fatalf("解析响应失败: %v", err)
	}
	if page.Total != 2 || len(page.Data) != 2 {
		t.Fatalf("total = %d, 数据 %d 条, 期望只有自己的 2 张订单", page.Total, len(page.Data))
	}
	for _, o := range page.Data {
		if o.UserID != 1 {
			t.Fatalf("普通用户看到了别人的订单: %+v", o)
		}
	}
}

// 管理员仍可按 user_id 过滤查看任意用户的订单。
func TestAdminListOrdersCanFilterAnyUser(t *testing.T) {
	orders := newFakeOrders()
	seedOrderForTest(t, orders, 1)
	seedOrderForTest(t, orders, 2)
	r := newTestRouterAs(t, 1, user.RoleAdmin, orders, newFakeProducts())

	w := do(r, http.MethodGet, "/api/orders?user_id=2", "")
	if w.Code != http.StatusOK {
		t.Fatalf("状态码 = %d, 期望 %d, body=%s", w.Code, http.StatusOK, w.Body)
	}

	var page Page
	if err := json.Unmarshal(w.Body.Bytes(), &page); err != nil {
		t.Fatalf("解析响应失败: %v", err)
	}
	if page.Total != 1 || page.Data[0].UserID != 2 {
		t.Fatalf("管理员按用户过滤结果不对: %+v", page)
	}
}

func TestNonAdminCannotReadOthersOrder(t *testing.T) {
	orders := newFakeOrders()
	o := seedOrderForTest(t, orders, 2)
	r := newTestRouterAs(t, 1, user.RoleUser, orders, newFakeProducts())

	w := do(r, http.MethodGet, fmt.Sprintf("/api/orders/%d", o.ID), "")
	if w.Code != http.StatusForbidden {
		t.Fatalf("状态码 = %d, 期望 %d, body=%s", w.Code, http.StatusForbidden, w.Body)
	}
	if !strings.Contains(w.Body.String(), "无权") {
		t.Fatalf("403 应该说明无权访问: %s", w.Body)
	}
}

func TestNonAdminCannotPayOrCancelOthersOrder(t *testing.T) {
	orders := newFakeOrders()
	products := newFakeProducts()
	o := seedOrderForTest(t, orders, 2)
	r := newTestRouterAs(t, 1, user.RoleUser, orders, products)

	for _, action := range []string{"pay", "cancel"} {
		w := do(r, http.MethodPost, fmt.Sprintf("/api/orders/%d/%s", o.ID, action), "")
		if w.Code != http.StatusForbidden {
			t.Fatalf("%s 状态码 = %d, 期望 %d, body=%s", action, w.Code, http.StatusForbidden, w.Body)
		}
	}
	if orders.orders[o.ID].Status != StatusCreated {
		t.Fatalf("越权操作改变了订单状态: %s", orders.orders[o.ID].Status)
	}
	if len(products.incCalls) != 0 || products.stock[1] != 10 {
		t.Fatalf("越权取消不应回补库存: incCalls=%v stock=%v", products.incCalls, products.stock)
	}
}

func TestNonAdminCanManageOwnOrder(t *testing.T) {
	orders := newFakeOrders()
	products := newFakeProducts()
	r := newTestRouterAs(t, 1, user.RoleUser, orders, products)

	if w := createOrder(t, r, `{"items":[{"product_id":1,"quantity":1}]}`); w.Code != http.StatusCreated {
		t.Fatalf("给自己下单失败: %d %s", w.Code, w.Body)
	}
	if w := do(r, http.MethodGet, "/api/orders/1", ""); w.Code != http.StatusOK {
		t.Fatalf("查看自己的订单失败: %d %s", w.Code, w.Body)
	}
	if w := do(r, http.MethodPost, "/api/orders/1/pay", ""); w.Code != http.StatusOK {
		t.Fatalf("支付自己的订单失败: %d %s", w.Code, w.Body)
	}
	if orders.orders[1].Status != StatusPaid {
		t.Fatalf("status = %q, 期望 %q", orders.orders[1].Status, StatusPaid)
	}

	if w := createOrder(t, r, `{"items":[{"product_id":2,"quantity":1}]}`); w.Code != http.StatusCreated {
		t.Fatalf("再下一单失败: %d %s", w.Code, w.Body)
	}
	if w := do(r, http.MethodPost, "/api/orders/2/cancel", ""); w.Code != http.StatusOK {
		t.Fatalf("取消自己的订单失败: %d %s", w.Code, w.Body)
	}
	if orders.orders[2].Status != StatusCancelled {
		t.Fatalf("status = %q, 期望 %q", orders.orders[2].Status, StatusCancelled)
	}
}

func TestAdminCanReadAndPayOthersOrder(t *testing.T) {
	orders := newFakeOrders()
	o := seedOrderForTest(t, orders, 2)
	r := newTestRouterAs(t, 1, user.RoleAdmin, orders, newFakeProducts())

	if w := do(r, http.MethodGet, fmt.Sprintf("/api/orders/%d", o.ID), ""); w.Code != http.StatusOK {
		t.Fatalf("管理员查看他人订单失败: %d %s", w.Code, w.Body)
	}
	if w := do(r, http.MethodPost, fmt.Sprintf("/api/orders/%d/pay", o.ID), ""); w.Code != http.StatusOK {
		t.Fatalf("管理员支付他人订单失败: %d %s", w.Code, w.Body)
	}
	if orders.orders[o.ID].Status != StatusPaid {
		t.Fatalf("status = %q, 期望 %q", orders.orders[o.ID].Status, StatusPaid)
	}
}

// 没经过 RequireAuth（没有 claims）时订单接口必须全部 401，且不能产生副作用。
func TestOrderHandlersRejectMissingClaims(t *testing.T) {
	orders := newFakeOrders()
	products := newFakeProducts()
	seedOrderForTest(t, orders, 1)

	gin.SetMode(gin.TestMode)
	r := gin.New()
	svc := &Service{reads: orders, tx: &fakeTx{products: products, orders: orders}}
	NewHandler(svc).Register(r.Group("/api"))

	cases := []struct{ method, path, body string }{
		{http.MethodGet, "/api/orders", ""},
		{http.MethodPost, "/api/orders", `{"user_id":1,"items":[{"product_id":1,"quantity":1}]}`},
		{http.MethodGet, "/api/orders/1", ""},
		{http.MethodPost, "/api/orders/1/pay", ""},
		{http.MethodPost, "/api/orders/1/cancel", ""},
	}
	for _, tc := range cases {
		w := do(r, tc.method, tc.path, tc.body)
		if w.Code != http.StatusUnauthorized {
			t.Fatalf("%s %s: 状态码 = %d, 期望 401, body=%s", tc.method, tc.path, w.Code, w.Body)
		}
	}
	if orders.orders[1].Status != StatusCreated || products.stock[1] != 10 || len(products.calls) != 0 {
		t.Fatalf("未登录请求不应产生副作用: order=%+v stock=%v calls=%v",
			orders.orders[1], products.stock, products.calls)
	}
}
