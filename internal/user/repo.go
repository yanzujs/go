package user

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"gindemo/internal/platform/sqlutil"
	"gindemo/internal/user/userdb"
)

// Repo 只负责和数据库打交道：执行 sqlc 生成的查询、把行模型转成领域模型、
// 翻译领域错误。SQL 全部在 internal/user/queries.sql 里，userdb 是
// `sqlc generate` 根据 schema 和它生成的类型安全代码，不允许手改。
type Repo struct {
	pool *pgxpool.Pool
	q    *userdb.Queries
}

func NewRepo(pool *pgxpool.Pool) *Repo {
	return &Repo{pool: pool, q: userdb.New(pool)}
}

// userFromRow 把 sqlc 的行模型转成领域模型。
// 数据库里 username/password_hash/active_session_id 允许 NULL，生成的字段是
// *string；领域层用空串表示"没有"，JSON 形状和之前保持一致。
// password_hash / active_session_id 是内部字段，故意不放进领域模型。
func userFromRow(u userdb.User) *User {
	username := ""
	if u.Username != nil {
		username = *u.Username
	}
	return &User{
		ID:        u.ID,
		Name:      u.Name,
		Username:  username,
		Role:      u.Role,
		Version:   u.Version,
		CreatedAt: u.CreatedAt,
		UpdatedAt: u.UpdatedAt,
	}
}

func usersFromRows(rows []userdb.User) []User {
	users := make([]User, 0, len(rows))
	for _, row := range rows {
		users = append(users, *userFromRow(row))
	}
	return users
}

// List 返回一页数据和过滤后的总条数。
// 排序字段和方向直接用参数传进 SQL 的 CASE 表达式，取值白名单由 Service 在
// 进入 Repo 前校验；这里不拼接任何用户输入到 SQL 字符串里。
func (r *Repo) List(ctx context.Context, f ListFilter) ([]User, int, error) {
	pattern := sqlutil.LikePattern(f.Query)

	total, err := r.q.CountUsers(ctx, pattern)
	if err != nil {
		return nil, 0, fmt.Errorf("统计用户总数: %w", err)
	}

	sortBy, sortDir := f.SortBy, f.Order
	if sortBy == "" {
		sortBy = "id"
	}
	if sortDir == "" {
		sortDir = "asc"
	}
	rows, err := r.q.ListUsers(ctx, userdb.ListUsersParams{
		Pattern: pattern,
		SortBy:  sortBy,
		SortDir: sortDir,
		Limit:   int64(f.Limit),
		Offset:  int64(f.Offset),
	})
	if err != nil {
		return nil, 0, fmt.Errorf("查询用户列表: %w", err)
	}
	return usersFromRows(rows), int(total), nil
}

func (r *Repo) Get(ctx context.Context, id int64) (*User, error) {
	row, err := r.q.GetUser(ctx, id)

	// "查无此人"是业务语义，翻译成领域错误再往上抛
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("查询用户 %d: %w", id, err)
	}
	return userFromRow(row), nil
}

// GetByUsername 是登录专用查询：一次拿到用户和密码哈希。
// 哈希单独返回而不是塞进 User，避免它被 JSON 序列化或写进缓存。
func (r *Repo) GetByUsername(ctx context.Context, username string) (*User, string, error) {
	row, err := r.q.GetUserByUsername(ctx, username)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, "", ErrNotFound
	}
	if err != nil {
		return nil, "", fmt.Errorf("按用户名查询用户 %q: %w", username, err)
	}
	hash := ""
	if row.PasswordHash != nil {
		hash = *row.PasswordHash
	}
	return userFromRow(row), hash, nil
}

// CreateUser 建一个可登录的普通账号。密码只收哈希，明文永远不进这一层。
// 用户名撞唯一索引时翻译成字段校验错误：预查有竞态（两个请求可能同时通过检查），
// 唯一索引才是最终裁判。角色写死为 RoleUser，注册接口没有提权的入口。
func (r *Repo) CreateUser(ctx context.Context, username, passwordHash string) (*User, error) {
	return r.CreateCredential(ctx, username, username, passwordHash, RoleUser)
}

// CreateCredential 建一个可登录账号：显示名和登录名可以不同，角色由调用方给定。
// 管理员建号接口会校验角色白名单后再走到这里；注册接口固定传 RoleUser。
// 用户名撞唯一索引时翻译成字段校验错误，让 handler 回 400 并带上 field=username。
func (r *Repo) CreateCredential(ctx context.Context, name, username, passwordHash, role string) (*User, error) {
	row, err := r.q.CreateCredentialUser(ctx, userdb.CreateCredentialUserParams{
		Name:         name,
		Username:     username,
		PasswordHash: passwordHash,
		Role:         role,
	})
	if err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23505" {
			return nil, invalid("username", "用户名已被使用")
		}
		return nil, fmt.Errorf("创建账号 %q: %w", username, err)
	}
	return userFromRow(row), nil
}

// UpsertCredential 建一个指定角色的可登录账号。用户名已存在就什么也不做，
// 这样每次启动都跑一遍也不会把用户后来改的密码重置掉。
// 返回 true 表示这次真的创建了新账号。
func (r *Repo) UpsertCredential(ctx context.Context, username, hash, role string) (bool, error) {
	n, err := r.q.UpsertCredential(ctx, userdb.UpsertCredentialParams{
		Name:         username,
		Username:     username,
		PasswordHash: hash,
		Role:         role,
	})
	if err != nil {
		return false, fmt.Errorf("创建登录账号 %q: %w", username, err)
	}
	return n > 0, nil
}

// EnsureRole 把指定用户名的账号角色改成 role，只动角色，不碰密码和其它资料。
// 用于老库升级后给种子管理员补角色；用户不存在时返回 ErrNotFound。
func (r *Repo) EnsureRole(ctx context.Context, username, role string) error {
	n, err := r.q.EnsureRole(ctx, userdb.EnsureRoleParams{Role: role, Username: username})
	if err != nil {
		return fmt.Errorf("更新账号 %q 的角色: %w", username, err)
	}
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

// SetActiveSession 把用户当前的登录会话换成 sessionID。
// 同一账号后一次登录直接覆盖前一次：库里只留最新的会话 ID，
// 旧 token 的 jti 对不上，下一次请求就会被中间件踢下线。
// 这是单条 UPDATE，并发登录时由 Postgres 的行锁保证最后提交的那个生效。
// 故意不改 version / updated_at：登录不算修改用户资料，不该影响乐观锁。
func (r *Repo) SetActiveSession(ctx context.Context, userID int64, sessionID string) error {
	n, err := r.q.SetActiveSession(ctx, userdb.SetActiveSessionParams{
		SessionID: sessionID,
		ID:        userID,
	})
	if err != nil {
		return fmt.Errorf("更新用户 %d 的会话: %w", userID, err)
	}
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

// IsSessionActive 判断 sessionID 是否仍是该用户当前唯一有效的会话。
// 用户不存在、从未登录、或者已被更新的登录顶掉，都返回 false。
func (r *Repo) IsSessionActive(ctx context.Context, userID int64, sessionID string) (bool, error) {
	if sessionID == "" {
		return false, nil
	}
	active, err := r.q.IsSessionActive(ctx, userdb.IsSessionActiveParams{
		ID:        userID,
		SessionID: sessionID,
	})
	if err != nil {
		return false, fmt.Errorf("查询用户 %d 的会话: %w", userID, err)
	}
	return active, nil
}

// CurrentRole 返回用户此刻在数据库里的角色。鉴权中间件每次请求都用它覆盖
// token 里的角色快照，所以角色被修改后立即生效，不必等旧 token 过期或重新登录。
func (r *Repo) CurrentRole(ctx context.Context, userID int64) (string, error) {
	role, err := r.q.GetUserRole(ctx, userID)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", ErrNotFound
	}
	if err != nil {
		return "", fmt.Errorf("查询用户 %d 的角色: %w", userID, err)
	}
	return role, nil
}

// CountLoginAdmins 返回"既有登录名又有密码哈希"的管理员数量。
// 生产环境启动时用它在未提供种子密码的情况下确认至少有一个可登录的管理员。
func (r *Repo) CountLoginAdmins(ctx context.Context) (int64, error) {
	n, err := r.q.CountLoginAdmins(ctx)
	if err != nil {
		return 0, fmt.Errorf("统计可登录管理员: %w", err)
	}
	return n, nil
}

func (r *Repo) Create(ctx context.Context, name string) (*User, error) {
	row, err := r.q.CreateUser(ctx, name)
	if err != nil {
		return nil, fmt.Errorf("创建用户: %w", err)
	}
	return userFromRow(row), nil
}

// Update 用乐观锁实现：只有客户端手里的版本和库里一致才更新。
// WHERE 里带 version 是原子操作，两个并发请求不可能都成功。
func (r *Repo) Update(ctx context.Context, id int64, name string, version int64) (*User, error) {
	row, err := r.q.UpdateUser(ctx, userdb.UpdateUserParams{
		Name:    name,
		ID:      id,
		Version: version,
	})
	if err == nil {
		return userFromRow(row), nil
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return nil, fmt.Errorf("更新用户 %d: %w", id, err)
	}

	// 一行都没更新到，有两种可能：人不存在，或版本对不上。再查一次区分。
	current, err := r.q.GetUserVersion(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("查询用户 %d 的版本: %w", id, err)
	}
	return nil, &ConflictError{CurrentVersion: current}
}

// UpdateRole 修改角色并做乐观锁检查。允许的角色值由 service 白名单校验，
// "只有管理员能调"由路由层的 RequireRole 保证。
func (r *Repo) UpdateRole(ctx context.Context, id int64, role string, version int64) (*User, error) {
	row, err := r.q.UpdateUserRole(ctx, userdb.UpdateUserRoleParams{
		Role:    role,
		ID:      id,
		Version: version,
	})
	if err == nil {
		return userFromRow(row), nil
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return nil, fmt.Errorf("更新用户 %d 的角色: %w", id, err)
	}

	current, err := r.q.GetUserVersion(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("查询用户 %d 的版本: %w", id, err)
	}
	return nil, &ConflictError{CurrentVersion: current}
}

func (r *Repo) Delete(ctx context.Context, id int64) error {
	n, err := r.q.DeleteUser(ctx, id)
	if err != nil {
		// 用户还有订单时外键会挡住删除。这是业务冲突，不是服务故障：
		// 返回 409 提示先处理订单，而不是把数据库错误漏成 500。
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23503" {
			return fmt.Errorf("%w: 该用户名下还有订单，不能删除", ErrInUse)
		}
		return fmt.Errorf("删除用户 %d: %w", id, err)
	}
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

// CreateBatch 用事务保证"要么全成功，要么一条都不写"。
func (r *Repo) CreateBatch(ctx context.Context, names []string) ([]User, error) {
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return nil, fmt.Errorf("开启事务: %w", err)
	}
	// Commit 之后再 Rollback 会返回 ErrTxClosed，忽略即可；
	// 这个 defer 保证任何提前 return 都会回滚，不会留下半截数据。
	defer func() { _ = tx.Rollback(ctx) }()

	qtx := r.q.WithTx(tx)
	users := make([]User, 0, len(names))
	for _, name := range names {
		row, err := qtx.CreateUser(ctx, name)
		if err != nil {
			return nil, fmt.Errorf("批量插入 %q: %w", name, err)
		}
		users = append(users, *userFromRow(row))
	}

	if err := tx.Commit(ctx); err != nil {
		return nil, fmt.Errorf("提交事务: %w", err)
	}
	return users, nil
}
