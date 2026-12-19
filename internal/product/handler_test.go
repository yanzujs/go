package product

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
)

// fakeRepo 证明 Repoer 接口的价值：不连数据库就能测 handler + service。
type fakeRepo struct {
	products map[int64]*Product
	nextID   int64
}

func newFakeRepo() *fakeRepo {
	return &fakeRepo{products: map[int64]*Product{}, nextID: 1}
}

func (f *fakeRepo) List(_ context.Context, filter ListFilter) ([]Product, int, error) {
	ids := make([]int64, 0, len(f.products))
	for id := range f.products {
		ids = append(ids, id)
	}
	sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })

	matched := make([]Product, 0, len(ids))
	for _, id := range ids {
		p := *f.products[id]
		if filter.Query != "" && !strings.Contains(p.Name, filter.Query) {
			continue
		}
		matched = append(matched, p)
	}

	if filter.Offset >= len(matched) {
		return []Product{}, len(matched), nil
	}
	end := filter.Offset + filter.Limit
	if end > len(matched) {
		end = len(matched)
	}
	return matched[filter.Offset:end], len(matched), nil
}

func (f *fakeRepo) Get(_ context.Context, id int64) (*Product, error) {
	p, ok := f.products[id]
	if !ok {
		return nil, ErrNotFound
	}
	return p, nil
}

func (f *fakeRepo) Create(_ context.Context, name string, priceCents int64, stock int) (*Product, error) {
	p := &Product{
		ID:         f.nextID,
		Name:       name,
		PriceCents: priceCents,
		Stock:      stock,
		Status:     StatusOnSale,
		Version:    1,
		CreatedAt:  time.Now(),
		UpdatedAt:  time.Now(),
	}
	f.nextID++
	f.products[p.ID] = p
	return p, nil
}

func (f *fakeRepo) Update(_ context.Context, id int64, in UpdateInput) (*Product, error) {
	p, ok := f.products[id]
	if !ok {
		return nil, ErrNotFound
	}
	if p.Version != in.Version {
		return nil, &ConflictError{CurrentVersion: p.Version}
	}
	if in.Name != nil {
		p.Name = *in.Name
	}
	if in.PriceCents != nil {
		p.PriceCents = *in.PriceCents
	}
	if in.Stock != nil {
		p.Stock = *in.Stock
	}
	if in.Status != nil {
		p.Status = *in.Status
	}
	p.Version++
	return p, nil
}

func (f *fakeRepo) Delete(_ context.Context, id int64) error {
	if _, ok := f.products[id]; !ok {
		return ErrNotFound
	}
	delete(f.products, id)
	return nil
}

func newTestRouter(t *testing.T, repo Repoer) *gin.Engine {
	t.Helper()
	gin.SetMode(gin.TestMode)
	r := gin.New()
	h := NewHandler(NewService(repo))
	g := r.Group("/api")
	h.Register(g)
	h.RegisterAdmin(g)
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

func TestGetProductNotFound(t *testing.T) {
	r := newTestRouter(t, newFakeRepo())

	w := do(r, http.MethodGet, "/api/products/99", "")

	if w.Code != http.StatusNotFound {
		t.Fatalf("状态码 = %d, 期望 %d, body=%s", w.Code, http.StatusNotFound, w.Body)
	}
}

func TestGetProductBadID(t *testing.T) {
	r := newTestRouter(t, newFakeRepo())

	w := do(r, http.MethodGet, "/api/products/abc", "")

	if w.Code != http.StatusBadRequest {
		t.Fatalf("状态码 = %d, 期望 %d, body=%s", w.Code, http.StatusBadRequest, w.Body)
	}
}

func TestCreateProduct(t *testing.T) {
	repo := newFakeRepo()
	r := newTestRouter(t, repo)

	w := do(r, http.MethodPost, "/api/products", `{"name":"  机械键盘  ","price_cents":29900,"stock":10}`)

	if w.Code != http.StatusCreated {
		t.Fatalf("状态码 = %d, 期望 %d, body=%s", w.Code, http.StatusCreated, w.Body)
	}

	var got Product
	if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil {
		t.Fatalf("解析响应失败: %v", err)
	}
	if got.Name != "机械键盘" || got.PriceCents != 29900 || got.Stock != 10 {
		t.Fatalf("返回内容不对: %+v", got)
	}
	if got.Status != StatusOnSale || got.Version != 1 {
		t.Fatalf("默认状态/版本不对: %+v", got)
	}
}

func TestCreateProductBlankName(t *testing.T) {
	repo := newFakeRepo()
	r := newTestRouter(t, repo)

	w := do(r, http.MethodPost, "/api/products", `{"name":"   ","price_cents":100,"stock":1}`)

	if w.Code != http.StatusBadRequest {
		t.Fatalf("状态码 = %d, 期望 %d, body=%s", w.Code, http.StatusBadRequest, w.Body)
	}
	if len(repo.products) != 0 {
		t.Fatalf("不应写入数据: %+v", repo.products)
	}
}

func TestCreateProductInvalidPrice(t *testing.T) {
	r := newTestRouter(t, newFakeRepo())

	w := do(r, http.MethodPost, "/api/products", `{"name":"x","price_cents":0,"stock":1}`)

	if w.Code != http.StatusBadRequest {
		t.Fatalf("状态码 = %d, 期望 %d, body=%s", w.Code, http.StatusBadRequest, w.Body)
	}
}

func TestCreateProductNegativeStock(t *testing.T) {
	r := newTestRouter(t, newFakeRepo())

	w := do(r, http.MethodPost, "/api/products", `{"name":"x","price_cents":100,"stock":-1}`)

	if w.Code != http.StatusBadRequest {
		t.Fatalf("状态码 = %d, 期望 %d, body=%s", w.Code, http.StatusBadRequest, w.Body)
	}
}

func TestPatchProduct(t *testing.T) {
	repo := newFakeRepo()
	r := newTestRouter(t, repo)
	p, _ := repo.Create(context.Background(), "键盘", 10000, 5)

	w := do(r, http.MethodPatch, fmt.Sprintf("/api/products/%d", p.ID),
		`{"price_cents":12000,"stock":8,"version":1}`)

	if w.Code != http.StatusOK {
		t.Fatalf("状态码 = %d, 期望 %d, body=%s", w.Code, http.StatusOK, w.Body)
	}
	if p.PriceCents != 12000 || p.Stock != 8 || p.Version != 2 {
		t.Fatalf("更新结果不对: %+v", p)
	}
}

func TestPatchProductNoFields(t *testing.T) {
	repo := newFakeRepo()
	r := newTestRouter(t, repo)
	p, _ := repo.Create(context.Background(), "键盘", 10000, 5)

	w := do(r, http.MethodPatch, fmt.Sprintf("/api/products/%d", p.ID), `{"version":1}`)

	if w.Code != http.StatusBadRequest {
		t.Fatalf("状态码 = %d, 期望 %d, body=%s", w.Code, http.StatusBadRequest, w.Body)
	}
}

func TestPatchProductMissingVersion(t *testing.T) {
	repo := newFakeRepo()
	r := newTestRouter(t, repo)
	p, _ := repo.Create(context.Background(), "键盘", 10000, 5)

	w := do(r, http.MethodPatch, fmt.Sprintf("/api/products/%d", p.ID), `{"stock":1}`)

	if w.Code != http.StatusBadRequest {
		t.Fatalf("状态码 = %d, 期望 %d, body=%s", w.Code, http.StatusBadRequest, w.Body)
	}
}

func TestPatchProductConflict(t *testing.T) {
	repo := newFakeRepo()
	r := newTestRouter(t, repo)
	p, _ := repo.Create(context.Background(), "键盘", 10000, 5)

	// 第一次成功：v1 → v2
	w := do(r, http.MethodPatch, fmt.Sprintf("/api/products/%d", p.ID), `{"stock":4,"version":1}`)
	if w.Code != http.StatusOK {
		t.Fatalf("第一次更新应成功, 状态码 = %d, body=%s", w.Code, w.Body)
	}

	// 第二次还拿 v1：冲突
	w = do(r, http.MethodPatch, fmt.Sprintf("/api/products/%d", p.ID), `{"stock":3,"version":1}`)
	if w.Code != http.StatusConflict {
		t.Fatalf("状态码 = %d, 期望 %d, body=%s", w.Code, http.StatusConflict, w.Body)
	}

	var got struct {
		CurrentVersion int64 `json:"current_version"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil {
		t.Fatalf("解析响应失败: %v", err)
	}
	if got.CurrentVersion != 2 {
		t.Fatalf("current_version = %d, 期望 2", got.CurrentVersion)
	}
}

func TestPatchProductInvalidStatus(t *testing.T) {
	repo := newFakeRepo()
	r := newTestRouter(t, repo)
	p, _ := repo.Create(context.Background(), "键盘", 10000, 5)

	w := do(r, http.MethodPatch, fmt.Sprintf("/api/products/%d", p.ID),
		`{"status":"deleted","version":1}`)

	if w.Code != http.StatusBadRequest {
		t.Fatalf("状态码 = %d, 期望 %d, body=%s", w.Code, http.StatusBadRequest, w.Body)
	}
}

func TestPatchProductOffShelf(t *testing.T) {
	repo := newFakeRepo()
	r := newTestRouter(t, repo)
	p, _ := repo.Create(context.Background(), "键盘", 10000, 5)

	w := do(r, http.MethodPatch, fmt.Sprintf("/api/products/%d", p.ID),
		`{"status":"off_shelf","version":1}`)

	if w.Code != http.StatusOK {
		t.Fatalf("状态码 = %d, 期望 %d, body=%s", w.Code, http.StatusOK, w.Body)
	}
	if p.Status != StatusOffShelf {
		t.Fatalf("状态没有更新: %+v", p)
	}
}

func TestPatchProductNotFound(t *testing.T) {
	r := newTestRouter(t, newFakeRepo())

	w := do(r, http.MethodPatch, "/api/products/999", `{"stock":1,"version":1}`)

	if w.Code != http.StatusNotFound {
		t.Fatalf("状态码 = %d, 期望 %d, body=%s", w.Code, http.StatusNotFound, w.Body)
	}
}

func TestDeleteProductNotFound(t *testing.T) {
	r := newTestRouter(t, newFakeRepo())

	w := do(r, http.MethodDelete, "/api/products/42", "")

	if w.Code != http.StatusNotFound {
		t.Fatalf("状态码 = %d, 期望 %d, body=%s", w.Code, http.StatusNotFound, w.Body)
	}
}

func TestListProductsPagination(t *testing.T) {
	repo := newFakeRepo()
	for _, name := range []string{"键盘", "鼠标", "显示器"} {
		if _, err := repo.Create(context.Background(), name, 1000, 1); err != nil {
			t.Fatal(err)
		}
	}
	r := newTestRouter(t, repo)

	w := do(r, http.MethodGet, "/api/products?limit=2&offset=1", "")

	if w.Code != http.StatusOK {
		t.Fatalf("状态码 = %d, 期望 %d, body=%s", w.Code, http.StatusOK, w.Body)
	}

	var page Page
	if err := json.Unmarshal(w.Body.Bytes(), &page); err != nil {
		t.Fatalf("解析响应失败: %v, body=%s", err, w.Body)
	}
	if page.Total != 3 || page.Count != 2 || len(page.Data) != 2 {
		t.Fatalf("分页结果不对: %+v", page)
	}
}

func TestListProductsInvalidLimit(t *testing.T) {
	r := newTestRouter(t, newFakeRepo())

	w := do(r, http.MethodGet, "/api/products?limit=1000", "")

	if w.Code != http.StatusBadRequest {
		t.Fatalf("状态码 = %d, 期望 %d, body=%s", w.Code, http.StatusBadRequest, w.Body)
	}
}

func TestListProductsInvalidSort(t *testing.T) {
	r := newTestRouter(t, newFakeRepo())

	w := do(r, http.MethodGet, "/api/products?sort=password", "")

	if w.Code != http.StatusBadRequest {
		t.Fatalf("状态码 = %d, 期望 %d, body=%s", w.Code, http.StatusBadRequest, w.Body)
	}
}

func TestListProductsFilter(t *testing.T) {
	repo := newFakeRepo()
	for _, name := range []string{"机械键盘", "薄膜键盘", "鼠标"} {
		if _, err := repo.Create(context.Background(), name, 1000, 1); err != nil {
			t.Fatal(err)
		}
	}
	r := newTestRouter(t, repo)

	w := do(r, http.MethodGet, "/api/products?q=键盘", "")

	var page Page
	if err := json.Unmarshal(w.Body.Bytes(), &page); err != nil {
		t.Fatalf("解析响应失败: %v", err)
	}
	if page.Total != 2 || page.Count != 2 {
		t.Fatalf("过滤结果不对: %+v", page)
	}
}
