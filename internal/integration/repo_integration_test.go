// Package integration_test 放需要真实 PostgreSQL 的仓储层集成测试。
//
// 运行方式：
//
//	TEST_DATABASE_URL='postgres://postgres@127.0.0.1:5432/gindemo_test?sslmode=disable' \
//	  go test ./internal/integration -count=1 -v
//
// 没设置 TEST_DATABASE_URL 时所有用例自动跳过，所以普通的 `go test ./...`
// 仍然只跑不依赖数据库的单元测试。CI 里起一个 Postgres 服务并设置该变量即可。
package integration_test

import (
	"context"
	"errors"
	"os"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"

	"gindemo/internal/order"
	"gindemo/internal/platform/db"
	"gindemo/internal/platform/page"
	"gindemo/internal/product"
	"gindemo/internal/user"
)

// newTestPool 连接测试库、执行迁移，并在用例前后清空业务表。
func newTestPool(t *testing.T) *pgxpool.Pool {
	t.Helper()

	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("未设置 TEST_DATABASE_URL，跳过需要 PostgreSQL 的集成测试")
	}

	ctx := context.Background()
	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatalf("连接测试数据库失败: %v", err)
	}
	// t.Cleanup 是后进先出：下面注册的清表会在 Close 之前执行。
	t.Cleanup(pool.Close)

	if err := pool.Ping(ctx); err != nil {
		t.Fatalf("测试数据库不可用: %v", err)
	}
	if err := db.Migrate(ctx, pool); err != nil {
		t.Fatalf("执行数据库迁移失败: %v", err)
	}
	truncateAll(t, pool)
	t.Cleanup(func() { truncateAll(t, pool) })
	return pool
}

func truncateAll(t *testing.T, pool *pgxpool.Pool) {
	t.Helper()
	_, err := pool.Exec(context.Background(),
		`TRUNCATE TABLE order_items, orders, products, users RESTART IDENTITY CASCADE`)
	if err != nil {
		t.Fatalf("清空测试数据失败: %v", err)
	}
}

func TestUserRepositoryAgainstPostgres(t *testing.T) {
	pool := newTestPool(t)
	ctx := context.Background()
	repo := user.NewRepo(pool)

	// Create / CreateBatch：普通用户没有登录名，角色默认是 user。
	alice, err := repo.Create(ctx, "alice")
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	if alice.ID == 0 || alice.Name != "alice" || alice.Role != user.RoleUser || alice.Username != "" {
		t.Fatalf("Create 返回值不对: %+v", alice)
	}
	batch, err := repo.CreateBatch(ctx, []string{"bob", "carol"})
	if err != nil || len(batch) != 2 {
		t.Fatalf("CreateBatch: users=%v err=%v", batch, err)
	}
	if batch[0].ID != alice.ID+1 || batch[1].Name != "carol" || batch[1].Role != user.RoleUser {
		t.Fatalf("CreateBatch 返回值不对: %+v", batch)
	}

	// List：排序 + 过滤 + COUNT 都在 SQL 里完成，扫描不靠手写 Scan。
	list, total, err := repo.List(ctx, user.ListFilter{SortBy: "name", Order: "desc", Limit: 10})
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if total != 3 || len(list) != 3 || list[0].Name != "carol" || list[2].Name != "alice" {
		t.Fatalf("List 结果不对: total=%d list=%+v", total, list)
	}
	found, total, err := repo.List(ctx, user.ListFilter{Query: "ali", SortBy: "id", Order: "asc", Limit: 10})
	if err != nil || total != 1 || len(found) != 1 || found[0].ID != alice.ID {
		t.Fatalf("List 过滤结果不对: total=%d found=%+v err=%v", total, found, err)
	}

	// Get + Update（乐观锁）：成功、版本冲突、用户不存在三条路径。
	got, err := repo.Get(ctx, alice.ID)
	if err != nil || got.Name != "alice" {
		t.Fatalf("Get: %+v err=%v", got, err)
	}
	updated, err := repo.Update(ctx, alice.ID, "alice2", alice.Version)
	if err != nil || updated.Version != alice.Version+1 || updated.Name != "alice2" {
		t.Fatalf("Update: %+v err=%v", updated, err)
	}
	_, err = repo.Update(ctx, alice.ID, "alice3", alice.Version)
	var conflict *user.ConflictError
	if !errors.Is(err, user.ErrConflict) || !errors.As(err, &conflict) || conflict.CurrentVersion != updated.Version {
		t.Fatalf("旧版本更新应该返回版本冲突: %v", err)
	}
	if _, err := repo.Update(ctx, 999999, "nobody", 1); !errors.Is(err, user.ErrNotFound) {
		t.Fatalf("更新不存在的用户应该是 ErrNotFound: %v", err)
	}
	if _, err := repo.Get(ctx, 999999); !errors.Is(err, user.ErrNotFound) {
		t.Fatalf("查询不存在的用户应该是 ErrNotFound: %v", err)
	}

	// 登录账号：创建、按用户名查回哈希、用户名唯一。
	loginUser, err := repo.CreateUser(ctx, "login_u", "hash-1")
	if err != nil || loginUser.Role != user.RoleUser || loginUser.Username != "login_u" {
		t.Fatalf("CreateUser: %+v err=%v", loginUser, err)
	}
	cred, hash, err := repo.GetByUsername(ctx, "login_u")
	if err != nil || hash != "hash-1" || cred.ID != loginUser.ID {
		t.Fatalf("GetByUsername: %+v hash=%q err=%v", cred, hash, err)
	}
	_, err = repo.CreateUser(ctx, "login_u", "hash-2")
	var ve *user.ValidationError
	if err == nil || !errors.As(err, &ve) || ve.Field != "username" {
		t.Fatalf("重复用户名应该翻译成 username 字段校验错误: %v", err)
	}

	// 单会话：新 sid 覆盖旧 sid。
	if err := repo.SetActiveSession(ctx, loginUser.ID, "sid-1"); err != nil {
		t.Fatalf("SetActiveSession: %v", err)
	}
	if ok, err := repo.IsSessionActive(ctx, loginUser.ID, "sid-1"); err != nil || !ok {
		t.Fatalf("sid-1 应该有效: ok=%v err=%v", ok, err)
	}
	if err := repo.SetActiveSession(ctx, loginUser.ID, "sid-2"); err != nil {
		t.Fatalf("SetActiveSession: %v", err)
	}
	if ok, _ := repo.IsSessionActive(ctx, loginUser.ID, "sid-1"); ok {
		t.Fatal("旧 sid 应该被顶掉")
	}
	if ok, _ := repo.IsSessionActive(ctx, loginUser.ID, "sid-2"); !ok {
		t.Fatal("新 sid 应该有效")
	}

	// 角色：EnsureRole / UpsertCredential；种子管理员已存在时只提升角色、不改密码。
	if err := repo.EnsureRole(ctx, "login_u", user.RoleAdmin); err != nil {
		t.Fatalf("EnsureRole: %v", err)
	}
	if err := repo.EnsureRole(ctx, "no_such_user", user.RoleAdmin); !errors.Is(err, user.ErrNotFound) {
		t.Fatalf("不存在的用户 EnsureRole 应该返回 ErrNotFound: %v", err)
	}
	created, err := repo.UpsertCredential(ctx, "seed_admin", "hash-seed", user.RoleAdmin)
	if err != nil || !created {
		t.Fatalf("UpsertCredential 首次应该创建: created=%v err=%v", created, err)
	}
	created, err = repo.UpsertCredential(ctx, "seed_admin", "other-hash", user.RoleAdmin)
	if err != nil || created {
		t.Fatalf("UpsertCredential 已存在时不应重复创建: created=%v err=%v", created, err)
	}

	if err := repo.EnsureRole(ctx, "login_u", user.RoleUser); err != nil {
		t.Fatalf("EnsureRole: %v", err)
	}
	wasCreated, err := user.EnsureAdmin(ctx, repo, "login_u", "new-password-123")
	if err != nil || wasCreated {
		t.Fatalf("EnsureAdmin 已存在账号应返回 created=false: created=%v err=%v", wasCreated, err)
	}
	promoted, protectedHash, err := repo.GetByUsername(ctx, "login_u")
	if err != nil || promoted.Role != user.RoleAdmin || protectedHash != "hash-1" {
		t.Fatalf("EnsureAdmin 应提升角色且不覆盖原密码: user=%+v hash=%q err=%v", promoted, protectedHash, err)
	}

	// Delete：成功之后第二次是不存在。
	if err := repo.Delete(ctx, alice.ID); err != nil {
		t.Fatalf("Delete: %v", err)
	}
	if err := repo.Delete(ctx, alice.ID); !errors.Is(err, user.ErrNotFound) {
		t.Fatalf("重复 Delete 应该返回 ErrNotFound: %v", err)
	}
}

func TestProductRepositoryAgainstPostgres(t *testing.T) {
	pool := newTestPool(t)
	ctx := context.Background()
	repo := product.NewRepo(pool)

	kb, err := repo.Create(ctx, "键盘", 9900, 10)
	if err != nil || kb.ID == 0 || kb.Stock != 10 || kb.Status != product.StatusOnSale {
		t.Fatalf("Create product: %+v err=%v", kb, err)
	}
	mouse, err := repo.Create(ctx, "鼠标", 4900, 5)
	if err != nil {
		t.Fatalf("Create product: %v", err)
	}

	// List 按价格倒序 / 模糊搜索。
	list, total, err := repo.List(ctx, product.ListFilter{SortBy: "price_cents", Order: "desc", Limit: 10})
	if err != nil || total != 2 || len(list) != 2 || list[0].ID != kb.ID {
		t.Fatalf("List 排序结果不对: total=%d list=%+v err=%v", total, list, err)
	}
	found, total, err := repo.List(ctx, product.ListFilter{Query: "鼠", SortBy: "id", Order: "asc", Limit: 10})
	if err != nil || total != 1 || len(found) != 1 || found[0].ID != mouse.ID {
		t.Fatalf("List 过滤结果不对: total=%d found=%+v err=%v", total, found, err)
	}

	// Get + 局部 Update + 乐观锁冲突。
	if got, err := repo.Get(ctx, kb.ID); err != nil || got.Name != "键盘" {
		t.Fatalf("Get product: %+v err=%v", got, err)
	}
	newStock := 8
	updated, err := repo.Update(ctx, kb.ID, product.UpdateInput{Stock: &newStock, Version: kb.Version})
	if err != nil || updated.Stock != 8 || updated.Name != "键盘" || updated.PriceCents != 9900 || updated.Version != kb.Version+1 {
		t.Fatalf("局部 Update 结果不对: %+v err=%v", updated, err)
	}
	_, err = repo.Update(ctx, kb.ID, product.UpdateInput{Name: stringPtr("新键盘"), Version: kb.Version})
	var conflict *product.ConflictError
	if !errors.Is(err, product.ErrConflict) || !errors.As(err, &conflict) || conflict.CurrentVersion != updated.Version {
		t.Fatalf("旧版本更新应该冲突: %v", err)
	}
	if _, err := repo.Update(ctx, 999999, product.UpdateInput{Name: stringPtr("x"), Version: 1}); !errors.Is(err, product.ErrNotFound) {
		t.Fatalf("更新不存在商品应该是 ErrNotFound: %v", err)
	}

	// 扣库存：成功、库存不足、下架、不存在。
	afterDecrease, err := repo.DecreaseStock(ctx, kb.ID, 2)
	if err != nil || afterDecrease.Stock != 6 {
		t.Fatalf("DecreaseStock: %+v err=%v", afterDecrease, err)
	}
	if _, err := repo.DecreaseStock(ctx, kb.ID, 1000); !errors.Is(err, product.ErrInsufficientStock) {
		t.Fatalf("库存不足应该返回 ErrInsufficientStock: %v", err)
	}
	offShelf := product.StatusOffShelf
	updated, err = repo.Update(ctx, kb.ID, product.UpdateInput{Status: &offShelf, Version: afterDecrease.Version})
	if err != nil || updated.Status != product.StatusOffShelf {
		t.Fatalf("下架更新失败: %+v err=%v", updated, err)
	}
	if _, err := repo.DecreaseStock(ctx, kb.ID, 1); !errors.Is(err, product.ErrOffShelf) {
		t.Fatalf("下架商品应该返回 ErrOffShelf: %v", err)
	}
	if _, err := repo.DecreaseStock(ctx, 999999, 1); !errors.Is(err, product.ErrNotFound) {
		t.Fatalf("不存在商品扣库存应该是 ErrNotFound: %v", err)
	}

	// 回补库存不检查 status：下架商品也能还库存。
	if err := repo.IncreaseStock(ctx, kb.ID, 3); err != nil {
		t.Fatalf("IncreaseStock: %v", err)
	}
	afterIncrease, err := repo.Get(ctx, kb.ID)
	if err != nil || afterIncrease.Stock != 9 {
		t.Fatalf("回补后库存 = %+v err=%v", afterIncrease, err)
	}
	if err := repo.IncreaseStock(ctx, 999999, 1); !errors.Is(err, product.ErrNotFound) {
		t.Fatalf("不存在商品回补库存应该是 ErrNotFound: %v", err)
	}

	if err := repo.Delete(ctx, mouse.ID); err != nil {
		t.Fatalf("Delete product: %v", err)
	}
	if err := repo.Delete(ctx, mouse.ID); !errors.Is(err, product.ErrNotFound) {
		t.Fatalf("重复 Delete 应该返回 ErrNotFound: %v", err)
	}
}

func TestOrderServiceAgainstPostgres(t *testing.T) {
	pool := newTestPool(t)
	ctx := context.Background()

	buyer, err := user.NewRepo(pool).Create(ctx, "buyer")
	if err != nil {
		t.Fatalf("创建买家失败: %v", err)
	}
	productRepo := product.NewRepo(pool)
	kb, err := productRepo.Create(ctx, "键盘", 9900, 10)
	if err != nil {
		t.Fatalf("创建商品失败: %v", err)
	}
	mouse, err := productRepo.Create(ctx, "鼠标", 4900, 2)
	if err != nil {
		t.Fatalf("创建商品失败: %v", err)
	}
	svc := order.NewService(pool)

	// 下单：跨 product / order 两个仓储的事务，扣库存 + 写订单 + 写明细。
	in := order.CreateInput{
		UserID:         buyer.ID,
		Items:          []order.ItemInput{{ProductID: kb.ID, Quantity: 2}, {ProductID: mouse.ID, Quantity: 1}},
		IdempotencyKey: "order-key-1",
	}
	created, err := svc.Create(ctx, in)
	if err != nil || created.Replayed || created.Order == nil {
		t.Fatalf("Create order: result=%+v err=%v", created, err)
	}
	o := created.Order
	if o.Status != order.StatusCreated || o.TotalCents != 2*9900+4900 || len(o.Items) != 2 {
		t.Fatalf("订单内容不对: %+v", o)
	}
	checkStock := func(t *testing.T, id int64, want int) {
		t.Helper()
		p, err := productRepo.Get(ctx, id)
		if err != nil || p.Stock != want {
			t.Fatalf("商品 %d 库存 = %+v err=%v, 期望 %d", id, p, err, want)
		}
	}
	checkStock(t, kb.ID, 8)
	checkStock(t, mouse.ID, 1)

	// 同 key 重放：返回同一张单，不再扣库存。
	replay, err := svc.Create(ctx, in)
	if err != nil || !replay.Replayed || replay.Order == nil || replay.Order.ID != o.ID {
		t.Fatalf("幂等重放不对: %+v err=%v", replay, err)
	}
	checkStock(t, kb.ID, 8)
	checkStock(t, mouse.ID, 1)

	// Get / List（含按用户过滤）。
	got, err := svc.Get(ctx, o.ID)
	if err != nil || len(got.Items) != 2 {
		t.Fatalf("Get order: %+v err=%v", got, err)
	}
	list, err := svc.List(ctx, order.ListFilter{
		Filter: page.Filter{SortBy: "total_cents", Order: "desc", Limit: 10},
	})
	if err != nil || list.Total != 1 || len(list.Data) != 1 || list.Data[0].ID != o.ID {
		t.Fatalf("List orders: %+v err=%v", list, err)
	}
	otherList, err := svc.List(ctx, order.ListFilter{
		Filter: page.Filter{SortBy: "id", Order: "asc", Limit: 10},
		UserID: buyer.ID + 1000,
	})
	if err != nil || otherList.Total != 0 || len(otherList.Data) != 0 {
		t.Fatalf("按用户过滤应该为空: %+v err=%v", otherList, err)
	}

	// 支付：created → paid，重复支付是状态冲突。
	paid, err := svc.Pay(ctx, o.ID)
	if err != nil || paid.Status != order.StatusPaid {
		t.Fatalf("Pay: %+v err=%v", paid, err)
	}
	_, err = svc.Pay(ctx, o.ID)
	var statusConflict *order.StatusConflictError
	if !errors.Is(err, order.ErrStatusConflict) || !errors.As(err, &statusConflict) || statusConflict.Current != order.StatusPaid {
		t.Fatalf("重复支付应该是状态冲突: %v", err)
	}

	// 已支付订单不能取消，库存不能变化。
	if _, err := svc.Cancel(ctx, o.ID); !errors.Is(err, order.ErrStatusConflict) {
		t.Fatalf("取消已支付订单应该是状态冲突: %v", err)
	}
	checkStock(t, kb.ID, 8)
	checkStock(t, mouse.ID, 1)

	// 新订单取消：状态 → cancelled，同时回补库存。
	second, err := svc.Create(ctx, order.CreateInput{
		UserID:         buyer.ID,
		Items:          []order.ItemInput{{ProductID: mouse.ID, Quantity: 1}},
		IdempotencyKey: "order-key-2",
	})
	if err != nil || second.Order == nil {
		t.Fatalf("创建第二张订单失败: %+v err=%v", second, err)
	}
	checkStock(t, mouse.ID, 0)
	cancelled, err := svc.Cancel(ctx, second.Order.ID)
	if err != nil || cancelled.Status != order.StatusCancelled {
		t.Fatalf("Cancel: %+v err=%v", cancelled, err)
	}
	checkStock(t, mouse.ID, 1)
	if _, err := svc.Cancel(ctx, second.Order.ID); !errors.Is(err, order.ErrStatusConflict) {
		t.Fatalf("重复取消应该是状态冲突: %v", err)
	}

	// 库存不足：同一事务里先扣的商品也必须回滚，不能留下半截修改。
	_, err = svc.Create(ctx, order.CreateInput{
		UserID: buyer.ID,
		Items:  []order.ItemInput{{ProductID: kb.ID, Quantity: 1}, {ProductID: mouse.ID, Quantity: 2}},
	})
	if !errors.Is(err, product.ErrInsufficientStock) {
		t.Fatalf("库存不足应该返回 ErrInsufficientStock: %v", err)
	}
	checkStock(t, kb.ID, 8)
	list, err = svc.List(ctx, order.ListFilter{
		Filter: page.Filter{SortBy: "id", Order: "asc", Limit: 10},
	})
	if err != nil || list.Total != 2 {
		t.Fatalf("回滚后应该只有 2 张订单: total=%v err=%v", list, err)
	}

	// 用户不存在：外键错误被翻译成 user_id 字段校验错误，已扣库存回滚。
	_, err = svc.Create(ctx, order.CreateInput{
		UserID: 999999,
		Items:  []order.ItemInput{{ProductID: kb.ID, Quantity: 1}},
	})
	var ve *order.ValidationError
	if !errors.As(err, &ve) || ve.Field != "user_id" {
		t.Fatalf("不存在的用户应该返回 user_id 校验错误: %v", err)
	}
	checkStock(t, kb.ID, 8)

	if _, err := svc.Get(ctx, 999999); !errors.Is(err, order.ErrNotFound) {
		t.Fatalf("查询不存在订单应该是 ErrNotFound: %v", err)
	}
}

func stringPtr(s string) *string { return &s }
