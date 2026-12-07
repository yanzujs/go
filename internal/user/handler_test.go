package user

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sort"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
)

// fakeRepo 证明 Repoer 接口的价值：不连数据库就能测 handler + service。
type fakeRepo struct {
	users  map[int64]*User
	nextID int64
}

func newFakeRepo() *fakeRepo {
	return &fakeRepo{users: map[int64]*User{}, nextID: 1}
}

func (f *fakeRepo) List(_ context.Context, filter ListFilter) ([]User, int, error) {
	ids := make([]int64, 0, len(f.users))
	for id := range f.users {
		ids = append(ids, id)
	}
	sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })

	matched := make([]User, 0, len(ids))
	for _, id := range ids {
		u := *f.users[id]
		if filter.Query != "" && !strings.Contains(u.Name, filter.Query) {
			continue
		}
		matched = append(matched, u)
	}

	if filter.Offset >= len(matched) {
		return []User{}, len(matched), nil
	}
	end := filter.Offset + filter.Limit
	if end > len(matched) {
		end = len(matched)
	}
	return matched[filter.Offset:end], len(matched), nil
}

func (f *fakeRepo) Get(_ context.Context, id int64) (*User, error) {
	u, ok := f.users[id]
	if !ok {
		return nil, ErrNotFound
	}
	return u, nil
}

func (f *fakeRepo) Create(_ context.Context, name string) (*User, error) {
	u := &User{ID: f.nextID, Name: name}
	f.nextID++
	f.users[u.ID] = u
	return u, nil
}

func (f *fakeRepo) Update(_ context.Context, id int64, name string) (*User, error) {
	u, ok := f.users[id]
	if !ok {
		return nil, ErrNotFound
	}
	u.Name = name
	return u, nil
}

func (f *fakeRepo) Delete(_ context.Context, id int64) error {
	if _, ok := f.users[id]; !ok {
		return ErrNotFound
	}
	delete(f.users, id)
	return nil
}

func (f *fakeRepo) CreateBatch(ctx context.Context, names []string) ([]User, error) {
	out := make([]User, 0, len(names))
	for _, name := range names {
		u, err := f.Create(ctx, name)
		if err != nil {
			return nil, err
		}
		out = append(out, *u)
	}
	return out, nil
}

func newTestRouter(repo Repoer) *gin.Engine {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	NewHandler(NewService(repo)).Register(r.Group("/api"))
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

func TestGetUserNotFound(t *testing.T) {
	r := newTestRouter(newFakeRepo())

	w := do(r, http.MethodGet, "/api/users/99", "")

	if w.Code != http.StatusNotFound {
		t.Fatalf("状态码 = %d, 期望 %d, body=%s", w.Code, http.StatusNotFound, w.Body)
	}
}

func TestGetUserBadID(t *testing.T) {
	r := newTestRouter(newFakeRepo())

	w := do(r, http.MethodGet, "/api/users/abc", "")

	if w.Code != http.StatusBadRequest {
		t.Fatalf("状态码 = %d, 期望 %d, body=%s", w.Code, http.StatusBadRequest, w.Body)
	}
}

func TestCreateUserTrimsName(t *testing.T) {
	repo := newFakeRepo()
	r := newTestRouter(repo)

	w := do(r, http.MethodPost, "/api/users", `{"name":"  alice  "}`)

	if w.Code != http.StatusCreated {
		t.Fatalf("状态码 = %d, 期望 %d, body=%s", w.Code, http.StatusCreated, w.Body)
	}
	if len(repo.users) != 1 || repo.users[1].Name != "alice" {
		t.Fatalf("落库内容不对: %+v", repo.users)
	}
}

func TestCreateUserBlankName(t *testing.T) {
	repo := newFakeRepo()
	r := newTestRouter(repo)

	w := do(r, http.MethodPost, "/api/users", `{"name":"   "}`)

	if w.Code != http.StatusBadRequest {
		t.Fatalf("状态码 = %d, 期望 %d, body=%s", w.Code, http.StatusBadRequest, w.Body)
	}
	if len(repo.users) != 0 {
		t.Fatalf("空白名字不应落库: %+v", repo.users)
	}
}

func TestCreateUserNameTooLong(t *testing.T) {
	r := newTestRouter(newFakeRepo())

	body := fmt.Sprintf(`{"name":%q}`, strings.Repeat("a", 51))
	w := do(r, http.MethodPost, "/api/users", body)

	if w.Code != http.StatusBadRequest {
		t.Fatalf("状态码 = %d, 期望 %d, body=%s", w.Code, http.StatusBadRequest, w.Body)
	}
}

func TestDeleteUserNotFound(t *testing.T) {
	r := newTestRouter(newFakeRepo())

	w := do(r, http.MethodDelete, "/api/users/42", "")

	if w.Code != http.StatusNotFound {
		t.Fatalf("状态码 = %d, 期望 %d, body=%s", w.Code, http.StatusNotFound, w.Body)
	}
}

func TestPatchUser(t *testing.T) {
	repo := newFakeRepo()
	r := newTestRouter(repo)
	u, _ := repo.Create(context.Background(), "alice")

	w := do(r, http.MethodPatch, fmt.Sprintf("/api/users/%d", u.ID), `{"name":"bob"}`)

	if w.Code != http.StatusOK {
		t.Fatalf("状态码 = %d, 期望 %d, body=%s", w.Code, http.StatusOK, w.Body)
	}
	if repo.users[u.ID].Name != "bob" {
		t.Fatalf("名字没有更新: %+v", repo.users[u.ID])
	}
}

func TestPatchUserMissingName(t *testing.T) {
	repo := newFakeRepo()
	r := newTestRouter(repo)
	u, _ := repo.Create(context.Background(), "alice")

	w := do(r, http.MethodPatch, fmt.Sprintf("/api/users/%d", u.ID), `{}`)

	if w.Code != http.StatusBadRequest {
		t.Fatalf("状态码 = %d, 期望 %d, body=%s", w.Code, http.StatusBadRequest, w.Body)
	}
	if repo.users[u.ID].Name != "alice" {
		t.Fatalf("不应修改: %+v", repo.users[u.ID])
	}
}

func TestPatchUserNotFound(t *testing.T) {
	r := newTestRouter(newFakeRepo())

	w := do(r, http.MethodPatch, "/api/users/999", `{"name":"bob"}`)

	if w.Code != http.StatusNotFound {
		t.Fatalf("状态码 = %d, 期望 %d, body=%s", w.Code, http.StatusNotFound, w.Body)
	}
}

func TestListPagination(t *testing.T) {
	repo := newFakeRepo()
	for _, name := range []string{"a", "b", "c"} {
		if _, err := repo.Create(context.Background(), name); err != nil {
			t.Fatal(err)
		}
	}
	r := newTestRouter(repo)

	w := do(r, http.MethodGet, "/api/users?limit=2&offset=1", "")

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
	if page.Limit != 2 || page.Offset != 1 {
		t.Fatalf("分页参数回显不对: %+v", page)
	}
}

func TestListInvalidLimit(t *testing.T) {
	r := newTestRouter(newFakeRepo())

	w := do(r, http.MethodGet, "/api/users?limit=1000", "")

	if w.Code != http.StatusBadRequest {
		t.Fatalf("状态码 = %d, 期望 %d, body=%s", w.Code, http.StatusBadRequest, w.Body)
	}
}

func TestListInvalidSort(t *testing.T) {
	r := newTestRouter(newFakeRepo())

	w := do(r, http.MethodGet, "/api/users?sort=passwd", "")

	if w.Code != http.StatusBadRequest {
		t.Fatalf("状态码 = %d, 期望 %d, body=%s", w.Code, http.StatusBadRequest, w.Body)
	}
}

func TestCreateBatch(t *testing.T) {
	repo := newFakeRepo()
	r := newTestRouter(repo)

	w := do(r, http.MethodPost, "/api/users/batch", `{"names":["alice","bob"]}`)

	if w.Code != http.StatusCreated {
		t.Fatalf("状态码 = %d, 期望 %d, body=%s", w.Code, http.StatusCreated, w.Body)
	}

	var got struct {
		Count int    `json:"count"`
		Data  []User `json:"data"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil {
		t.Fatalf("解析响应失败: %v", err)
	}
	if got.Count != 2 || len(repo.users) != 2 {
		t.Fatalf("批量插入结果不对: %+v, repo=%+v", got, repo.users)
	}
}

func TestCreateBatchEmpty(t *testing.T) {
	r := newTestRouter(newFakeRepo())

	w := do(r, http.MethodPost, "/api/users/batch", `{"names":[]}`)

	if w.Code != http.StatusBadRequest {
		t.Fatalf("状态码 = %d, 期望 %d, body=%s", w.Code, http.StatusBadRequest, w.Body)
	}
}

func TestCreateBatchInvalidItem(t *testing.T) {
	repo := newFakeRepo()
	r := newTestRouter(repo)

	w := do(r, http.MethodPost, "/api/users/batch", `{"names":["ok","   "]}`)

	if w.Code != http.StatusBadRequest {
		t.Fatalf("状态码 = %d, 期望 %d, body=%s", w.Code, http.StatusBadRequest, w.Body)
	}
	if len(repo.users) != 0 {
		t.Fatalf("校验失败时不应写入任何数据: %+v", repo.users)
	}
}
