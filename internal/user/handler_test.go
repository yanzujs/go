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
	"time"

	"github.com/gin-gonic/gin"

	"gindemo/internal/middleware"
	"gindemo/internal/platform/token"
)

// fakeRepo 证明 Repoer 接口的价值：不连数据库就能测 handler + service。
// 它自己也实现了乐观锁语义，才能测出 409。
type fakeRepo struct {
	users       map[int64]*User
	nextID      int64
	getCalls    int
	updateCalls int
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
	f.getCalls++
	u, ok := f.users[id]
	if !ok {
		return nil, ErrNotFound
	}
	return u, nil
}

func (f *fakeRepo) Create(_ context.Context, name string) (*User, error) {
	u := &User{ID: f.nextID, Name: name, Role: RoleUser, Version: 1}
	f.nextID++
	f.users[u.ID] = u
	return u, nil
}

func (f *fakeRepo) Update(_ context.Context, id int64, name string, version int64) (*User, error) {
	f.updateCalls++
	u, ok := f.users[id]
	if !ok {
		return nil, ErrNotFound
	}
	if u.Version != version {
		return nil, &ConflictError{CurrentVersion: u.Version}
	}
	u.Name = name
	u.Version++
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

// newTestRouter 顺手注册 Close 清理，否则每个测试都会留下一个后台清理 goroutine。
func newTestRouter(t *testing.T, repo Repoer) *gin.Engine {
	t.Helper()
	gin.SetMode(gin.TestMode)
	svc := NewService(repo, newMemCache(time.Minute))
	t.Cleanup(svc.Close)

	r := gin.New()
	h := NewHandler(svc)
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

func TestGetUserNotFound(t *testing.T) {
	r := newTestRouter(t, newFakeRepo())

	w := do(r, http.MethodGet, "/api/users/99", "")

	if w.Code != http.StatusNotFound {
		t.Fatalf("状态码 = %d, 期望 %d, body=%s", w.Code, http.StatusNotFound, w.Body)
	}
}

func TestGetUserBadID(t *testing.T) {
	r := newTestRouter(t, newFakeRepo())

	w := do(r, http.MethodGet, "/api/users/abc", "")

	if w.Code != http.StatusBadRequest {
		t.Fatalf("状态码 = %d, 期望 %d, body=%s", w.Code, http.StatusBadRequest, w.Body)
	}
}

func TestCreateUserTrimsName(t *testing.T) {
	repo := newFakeRepo()
	r := newTestRouter(t, repo)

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
	r := newTestRouter(t, repo)

	w := do(r, http.MethodPost, "/api/users", `{"name":"   "}`)

	if w.Code != http.StatusBadRequest {
		t.Fatalf("状态码 = %d, 期望 %d, body=%s", w.Code, http.StatusBadRequest, w.Body)
	}
	if len(repo.users) != 0 {
		t.Fatalf("空白名字不应落库: %+v", repo.users)
	}
}

func TestCreateUserNameTooLong(t *testing.T) {
	r := newTestRouter(t, newFakeRepo())

	body := fmt.Sprintf(`{"name":%q}`, strings.Repeat("a", 51))
	w := do(r, http.MethodPost, "/api/users", body)

	if w.Code != http.StatusBadRequest {
		t.Fatalf("状态码 = %d, 期望 %d, body=%s", w.Code, http.StatusBadRequest, w.Body)
	}
}

func TestDeleteUserNotFound(t *testing.T) {
	r := newTestRouter(t, newFakeRepo())

	w := do(r, http.MethodDelete, "/api/users/42", "")

	if w.Code != http.StatusNotFound {
		t.Fatalf("状态码 = %d, 期望 %d, body=%s", w.Code, http.StatusNotFound, w.Body)
	}
}

func TestPatchUser(t *testing.T) {
	repo := newFakeRepo()
	r := newTestRouter(t, repo)
	u, _ := repo.Create(context.Background(), "alice")

	body := fmt.Sprintf(`{"name":"bob","version":%d}`, u.Version)
	w := do(r, http.MethodPatch, fmt.Sprintf("/api/users/%d", u.ID), body)

	if w.Code != http.StatusOK {
		t.Fatalf("状态码 = %d, 期望 %d, body=%s", w.Code, http.StatusOK, w.Body)
	}
	if repo.users[u.ID].Name != "bob" {
		t.Fatalf("名字没有更新: %+v", repo.users[u.ID])
	}
	if repo.users[u.ID].Version != 2 {
		t.Fatalf("版本号应该 +1: %+v", repo.users[u.ID])
	}
}

func TestPatchUserConflict(t *testing.T) {
	repo := newFakeRepo()
	r := newTestRouter(t, repo)
	u, _ := repo.Create(context.Background(), "alice")

	// 第一次：版本 1 → 2，成功
	w := do(r, http.MethodPatch, fmt.Sprintf("/api/users/%d", u.ID), `{"name":"bob","version":1}`)
	if w.Code != http.StatusOK {
		t.Fatalf("第一次更新应成功, 状态码 = %d, body=%s", w.Code, w.Body)
	}

	// 第二次：还拿着旧版本 1，应该冲突
	w = do(r, http.MethodPatch, fmt.Sprintf("/api/users/%d", u.ID), `{"name":"carol","version":1}`)
	if w.Code != http.StatusConflict {
		t.Fatalf("状态码 = %d, 期望 %d, body=%s", w.Code, http.StatusConflict, w.Body)
	}
	if repo.users[u.ID].Name != "bob" {
		t.Fatalf("冲突时不应覆盖别人的修改: %+v", repo.users[u.ID])
	}

	var got struct {
		CurrentVersion int64 `json:"current_version"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil {
		t.Fatalf("解析响应失败: %v", err)
	}
	if got.CurrentVersion != 2 {
		t.Fatalf("current_version = %d, 期望 2, body=%s", got.CurrentVersion, w.Body)
	}
}

// 通用更新接口只认 name / version，body 里带 role 必须被忽略，否则普通用户能自己提权。
func TestPatchUserCannotChangeRole(t *testing.T) {
	repo := newFakeRepo()
	r := newTestRouter(t, repo)
	u, _ := repo.Create(context.Background(), "alice")

	body := fmt.Sprintf(`{"name":"bob","version":%d,"role":"admin"}`, u.Version)
	w := do(r, http.MethodPatch, fmt.Sprintf("/api/users/%d", u.ID), body)

	if w.Code != http.StatusOK {
		t.Fatalf("状态码 = %d, 期望 %d, body=%s", w.Code, http.StatusOK, w.Body)
	}
	if repo.users[u.ID].Role != RoleUser {
		t.Fatalf("PATCH /users/:id 不应该能改角色, role=%q", repo.users[u.ID].Role)
	}
}

func TestPatchUserMissingVersion(t *testing.T) {
	repo := newFakeRepo()
	r := newTestRouter(t, repo)
	u, _ := repo.Create(context.Background(), "alice")

	w := do(r, http.MethodPatch, fmt.Sprintf("/api/users/%d", u.ID), `{"name":"bob"}`)

	if w.Code != http.StatusBadRequest {
		t.Fatalf("状态码 = %d, 期望 %d, body=%s", w.Code, http.StatusBadRequest, w.Body)
	}
}

func TestPatchUserMissingName(t *testing.T) {
	repo := newFakeRepo()
	r := newTestRouter(t, repo)
	u, _ := repo.Create(context.Background(), "alice")

	w := do(r, http.MethodPatch, fmt.Sprintf("/api/users/%d", u.ID), `{"version":1}`)

	if w.Code != http.StatusBadRequest {
		t.Fatalf("状态码 = %d, 期望 %d, body=%s", w.Code, http.StatusBadRequest, w.Body)
	}
	if repo.users[u.ID].Name != "alice" {
		t.Fatalf("不应修改: %+v", repo.users[u.ID])
	}
}

func TestPatchUserNotFound(t *testing.T) {
	r := newTestRouter(t, newFakeRepo())

	w := do(r, http.MethodPatch, "/api/users/999", `{"name":"bob","version":1}`)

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
	r := newTestRouter(t, repo)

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
	r := newTestRouter(t, newFakeRepo())

	w := do(r, http.MethodGet, "/api/users?limit=1000", "")

	if w.Code != http.StatusBadRequest {
		t.Fatalf("状态码 = %d, 期望 %d, body=%s", w.Code, http.StatusBadRequest, w.Body)
	}
}

func TestListInvalidSort(t *testing.T) {
	r := newTestRouter(t, newFakeRepo())

	w := do(r, http.MethodGet, "/api/users?sort=passwd", "")

	if w.Code != http.StatusBadRequest {
		t.Fatalf("状态码 = %d, 期望 %d, body=%s", w.Code, http.StatusBadRequest, w.Body)
	}
}

func TestCreateBatch(t *testing.T) {
	repo := newFakeRepo()
	r := newTestRouter(t, repo)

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
	r := newTestRouter(t, newFakeRepo())

	w := do(r, http.MethodPost, "/api/users/batch", `{"names":[]}`)

	if w.Code != http.StatusBadRequest {
		t.Fatalf("状态码 = %d, 期望 %d, body=%s", w.Code, http.StatusBadRequest, w.Body)
	}
}

func TestCreateBatchInvalidItem(t *testing.T) {
	repo := newFakeRepo()
	r := newTestRouter(t, repo)

	w := do(r, http.MethodPost, "/api/users/batch", `{"names":["ok","   "]}`)

	if w.Code != http.StatusBadRequest {
		t.Fatalf("状态码 = %d, 期望 %d, body=%s", w.Code, http.StatusBadRequest, w.Body)
	}
	if len(repo.users) != 0 {
		t.Fatalf("校验失败时不应写入任何数据: %+v", repo.users)
	}
}

// 缓存测试：同一个 id 连续读两次，repo 只应该被打到一次。
func TestGetUserUsesCache(t *testing.T) {
	repo := newFakeRepo()
	r := newTestRouter(t, repo)
	u, _ := repo.Create(context.Background(), "alice")
	path := fmt.Sprintf("/api/users/%d", u.ID)

	do(r, http.MethodGet, path, "")
	do(r, http.MethodGet, path, "")

	if repo.getCalls != 1 {
		t.Fatalf("repo.Get 被调用 %d 次, 期望 1 次（第二次应命中缓存）", repo.getCalls)
	}
}

// 更新成功后缓存必须刷新，下一次 GET 不能拿到旧数据。
func TestUpdateRefreshesCache(t *testing.T) {
	repo := newFakeRepo()
	r := newTestRouter(t, repo)
	u, _ := repo.Create(context.Background(), "alice")
	path := fmt.Sprintf("/api/users/%d", u.ID)

	do(r, http.MethodGet, path, "") // 先把 v1 读进缓存

	w := do(r, http.MethodPatch, path, `{"name":"bob","version":1}`)
	if w.Code != http.StatusOK {
		t.Fatalf("更新失败: %d, body=%s", w.Code, w.Body)
	}

	w = do(r, http.MethodGet, path, "")

	var got User
	if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil {
		t.Fatalf("解析响应失败: %v", err)
	}
	if got.Name != "bob" || got.Version != 2 {
		t.Fatalf("缓存没有刷新: %+v", got)
	}
	if repo.getCalls != 1 {
		t.Fatalf("repo.Get 被调用 %d 次, 期望 1 次", repo.getCalls)
	}
}

// 删除成功后缓存也要清掉，否则 GET 会从缓存里"复活"这个用户。
func TestDeleteRemovesCache(t *testing.T) {
	repo := newFakeRepo()
	r := newTestRouter(t, repo)
	u, _ := repo.Create(context.Background(), "alice")
	path := fmt.Sprintf("/api/users/%d", u.ID)

	do(r, http.MethodGet, path, "")
	if w := do(r, http.MethodDelete, path, ""); w.Code != http.StatusOK {
		t.Fatalf("删除失败: %d, body=%s", w.Code, w.Body)
	}

	w := do(r, http.MethodGet, path, "")
	if w.Code != http.StatusNotFound {
		t.Fatalf("状态码 = %d, 期望 %d（缓存里不应还有已删除的用户）, body=%s",
			w.Code, http.StatusNotFound, w.Body)
	}
}

// newAuthedRouter 模拟 RequireAuth：直接往 gin.Context 里塞 claims，
// 这样测 /users/me 不用真造一个 JWT。
func newAuthedRouter(t *testing.T, repo Repoer, userID int64) *gin.Engine {
	t.Helper()
	gin.SetMode(gin.TestMode)
	svc := NewService(repo, newMemCache(time.Minute))
	t.Cleanup(svc.Close)

	r := gin.New()
	g := r.Group("/api")
	g.Use(func(c *gin.Context) {
		c.Set(middleware.CurrentUserKey, &token.Claims{UserID: userID})
		c.Next()
	})
	h := NewHandler(svc)
	h.Register(g)
	h.RegisterAdmin(g)
	return r
}

func TestGetCurrentUser(t *testing.T) {
	repo := newFakeRepo()
	ctx := context.Background()
	me, _ := repo.Create(ctx, "管理员")
	if _, err := repo.Create(ctx, "别人"); err != nil {
		t.Fatalf("准备数据失败: %v", err)
	}

	r := newAuthedRouter(t, repo, me.ID)
	w := do(r, http.MethodGet, "/api/users/me", "")
	if w.Code != http.StatusOK {
		t.Fatalf("状态码 = %d, 期望 %d, body=%s", w.Code, http.StatusOK, w.Body)
	}

	var u User
	if err := json.Unmarshal(w.Body.Bytes(), &u); err != nil {
		t.Fatalf("解析响应失败: %v, body=%s", err, w.Body)
	}
	if u.ID != me.ID || u.Name != "管理员" {
		t.Fatalf("返回的是 user=%+v, 期望 claims 指向的 %+v", u, me)
	}
}

// 没经过 RequireAuth（比如换分组挂载、单测直接调）时不能把 nil 解引用成 500。
func TestGetCurrentUserWithoutClaims(t *testing.T) {
	r := newTestRouter(t, newFakeRepo())

	w := do(r, http.MethodGet, "/api/users/me", "")
	if w.Code != http.StatusUnauthorized {
		t.Fatalf("状态码 = %d, 期望 %d, body=%s", w.Code, http.StatusUnauthorized, w.Body)
	}
}

// token 还有效，但用户已经被删了：应该 404，而不是返回空对象。
func TestGetCurrentUserNotFound(t *testing.T) {
	r := newAuthedRouter(t, newFakeRepo(), 999)

	w := do(r, http.MethodGet, "/api/users/me", "")
	if w.Code != http.StatusNotFound {
		t.Fatalf("状态码 = %d, 期望 %d, body=%s", w.Code, http.StatusNotFound, w.Body)
	}
}
