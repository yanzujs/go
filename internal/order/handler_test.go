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

	"gindemo/internal/product"
)

// --- 假的订单存储 ---

type fakeOrders struct {
	orders map[int64]*Order
	nextID int64
}

func newFakeOrders() *fakeOrders {
	return &fakeOrders{orders: map[int64]*Order{}, nextID: 1}
}

func (f *fakeOrders) Create(_ context.Context, userID int64, items []Item) (*Order, error) {
	if userID == 999 {
		// 模拟外键失败被 repo 翻译成校验错误
		return nil, invalid("user_id", "用户不存在")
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
	stock  map[int64]int
	price  map[int64]int64
	name   map[int64]string
	status map[int64]string
	calls  []int64 // 记录扣库存的调用顺序，用来验证按 product_id 排序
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
	gin.SetMode(gin.TestMode)
	r := gin.New()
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
	}); err != nil {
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
		}); err != nil {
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
