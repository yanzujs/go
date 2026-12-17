package user

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"gindemo/internal/platform/sqlutil"
)

const (
	// username 允许为 NULL，扫描进 string 会报错，所以统一 COALESCE 成空串。
	userColumns = `id, name, COALESCE(username, '') AS username, version, created_at, updated_at`
	insertUser  = `INSERT INTO users (name) VALUES ($1) RETURNING ` + userColumns
)

// Repo 只负责和数据库打交道：拼 SQL、扫描结果。它不认识 HTTP，也不 import gin。
type Repo struct {
	pool *pgxpool.Pool
}

func NewRepo(pool *pgxpool.Pool) *Repo {
	return &Repo{pool: pool}
}

// orderClause 只接受白名单里的列和方向，绝不把用户输入直接拼进 SQL。
func orderClause(sortBy, order string) string {
	col := "id"
	switch sortBy {
	case "name":
		col = "name"
	case "created_at":
		col = "created_at"
	case "updated_at":
		col = "updated_at"
	}

	dir := "ASC"
	if strings.EqualFold(order, "desc") {
		dir = "DESC"
	}
	return col + " " + dir
}

// List 返回一页数据和过滤后的总条数。
// 总条数与分页数据分两次查询，逻辑直白，也避免窗口函数在空页时的边界问题。
func (r *Repo) List(ctx context.Context, f ListFilter) ([]User, int, error) {
	pattern := sqlutil.LikePattern(f.Query)

	var total int
	if err := r.pool.QueryRow(ctx,
		`SELECT COUNT(*) FROM users WHERE name ILIKE $1 ESCAPE '\'`, pattern,
	).Scan(&total); err != nil {
		return nil, 0, fmt.Errorf("统计用户总数: %w", err)
	}

	query := `SELECT ` + userColumns + ` FROM users WHERE name ILIKE $1 ESCAPE '\' ORDER BY ` +
		orderClause(f.SortBy, f.Order) + ` LIMIT $2 OFFSET $3`
	rows, err := r.pool.Query(ctx, query, pattern, f.Limit, f.Offset)
	if err != nil {
		return nil, 0, fmt.Errorf("查询用户列表: %w", err)
	}
	defer rows.Close()

	users := make([]User, 0, f.Limit)
	for rows.Next() {
		var u User
		if err := rows.Scan(&u.ID, &u.Name, &u.Username, &u.Version, &u.CreatedAt, &u.UpdatedAt); err != nil {
			return nil, 0, fmt.Errorf("扫描用户行: %w", err)
		}
		users = append(users, u)
	}
	// 遍历结束后一定要检查 rows.Err()，否则会漏掉中途的错误
	if err := rows.Err(); err != nil {
		return nil, 0, fmt.Errorf("遍历用户行: %w", err)
	}
	return users, total, nil
}

func (r *Repo) Get(ctx context.Context, id int64) (*User, error) {
	var u User
	err := r.pool.QueryRow(ctx,
		`SELECT `+userColumns+` FROM users WHERE id = $1`, id,
	).Scan(&u.ID, &u.Name, &u.Username, &u.Version, &u.CreatedAt, &u.UpdatedAt)

	// "查无此人"是业务语义，翻译成领域错误再往上抛
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("查询用户 %d: %w", id, err)
	}
	return &u, nil
}

// GetByUsername 是登录专用查询：一次拿到用户和密码哈希。
// 哈希单独返回而不是塞进 User，避免它被 JSON 序列化或写进缓存。
func (r *Repo) GetByUsername(ctx context.Context, username string) (*User, string, error) {
	var u User
	var hash string
	err := r.pool.QueryRow(ctx,
		`SELECT `+userColumns+`, COALESCE(password_hash, '') FROM users WHERE username = $1`,
		username,
	).Scan(&u.ID, &u.Name, &u.Username, &u.Version, &u.CreatedAt, &u.UpdatedAt, &hash)

	if errors.Is(err, pgx.ErrNoRows) {
		return nil, "", ErrNotFound
	}
	if err != nil {
		return nil, "", fmt.Errorf("按用户名查询用户 %q: %w", username, err)
	}
	return &u, hash, nil
}

// CreateUser 建一个可登录的账号。密码只收哈希，明文永远不进这一层。
// 用户名撞唯一索引时翻译成字段校验错误：预查有竞态（两个请求可能同时通过检查），
// 唯一索引才是最终裁判，所以这里不预查、直接插。
func (r *Repo) CreateUser(ctx context.Context, username, passwordHash string) (*User, error) {
	var u User
	err := r.pool.QueryRow(ctx,
		`INSERT INTO users (name, username, password_hash) VALUES ($1, $1, $2) RETURNING `+userColumns,
		username, passwordHash,
	).Scan(&u.ID, &u.Name, &u.Username, &u.Version, &u.CreatedAt, &u.UpdatedAt)
	if err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23505" {
			return nil, invalid("username", "用户名已被使用")
		}
		return nil, fmt.Errorf("创建账号 %q: %w", username, err)
	}
	return &u, nil
}

// UpsertCredential 建一个可登录的账号。用户名已存在就什么也不做，
// 这样每次启动都跑一遍也不会把用户后来改的密码重置掉。
// 返回 true 表示这次真的创建了新账号。
func (r *Repo) UpsertCredential(ctx context.Context, username, hash string) (bool, error) {
	tag, err := r.pool.Exec(ctx,
		`INSERT INTO users (name, username, password_hash) VALUES ($1, $2, $3)
		 ON CONFLICT (username) DO NOTHING`,
		username, username, hash,
	)
	if err != nil {
		return false, fmt.Errorf("创建登录账号 %q: %w", username, err)
	}
	return tag.RowsAffected() > 0, nil
}

// SetActiveSession 把用户当前的登录会话换成 sessionID。
// 同一账号后一次登录直接覆盖前一次：库里只留最新的会话 ID，
// 旧 token 的 jti 对不上，下一次请求就会被中间件踢下线。
// 这是单条 UPDATE，并发登录时由 Postgres 的行锁保证最后提交的那个生效。
// 故意不改 version / updated_at：登录不算修改用户资料，不该影响乐观锁。
func (r *Repo) SetActiveSession(ctx context.Context, userID int64, sessionID string) error {
	tag, err := r.pool.Exec(ctx,
		`UPDATE users SET active_session_id = $1 WHERE id = $2`,
		sessionID, userID,
	)
	if err != nil {
		return fmt.Errorf("更新用户 %d 的会话: %w", userID, err)
	}
	if tag.RowsAffected() == 0 {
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
	var active bool
	err := r.pool.QueryRow(ctx,
		`SELECT EXISTS (SELECT 1 FROM users WHERE id = $1 AND active_session_id = $2)`,
		userID, sessionID,
	).Scan(&active)
	if err != nil {
		return false, fmt.Errorf("查询用户 %d 的会话: %w", userID, err)
	}
	return active, nil
}

func (r *Repo) Create(ctx context.Context, name string) (*User, error) {
	var u User
	err := r.pool.QueryRow(ctx, insertUser, name).
		Scan(&u.ID, &u.Name, &u.Username, &u.Version, &u.CreatedAt, &u.UpdatedAt)
	if err != nil {
		return nil, fmt.Errorf("创建用户: %w", err)
	}
	return &u, nil
}

// Update 用乐观锁实现：只有客户端手里的版本和库里一致才更新。
// WHERE 里带 version 是原子操作，两个并发请求不可能都成功。
func (r *Repo) Update(ctx context.Context, id int64, name string, version int64) (*User, error) {
	var u User
	err := r.pool.QueryRow(ctx,
		`UPDATE users
		 SET name = $1, version = version + 1, updated_at = now()
		 WHERE id = $2 AND version = $3
		 RETURNING `+userColumns,
		name, id, version,
	).Scan(&u.ID, &u.Name, &u.Username, &u.Version, &u.CreatedAt, &u.UpdatedAt)

	if err == nil {
		return &u, nil
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return nil, fmt.Errorf("更新用户 %d: %w", id, err)
	}

	// 一行都没更新到，有两种可能：人不存在，或版本对不上。再查一次区分。
	var current int64
	err = r.pool.QueryRow(ctx, `SELECT version FROM users WHERE id = $1`, id).Scan(&current)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("查询用户 %d 的版本: %w", id, err)
	}
	return nil, &ConflictError{CurrentVersion: current}
}

func (r *Repo) Delete(ctx context.Context, id int64) error {
	tag, err := r.pool.Exec(ctx, `DELETE FROM users WHERE id = $1`, id)
	if err != nil {
		return fmt.Errorf("删除用户 %d: %w", id, err)
	}
	if tag.RowsAffected() == 0 {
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

	users := make([]User, 0, len(names))
	for _, name := range names {
		var u User
		err := tx.QueryRow(ctx, insertUser, name).
			Scan(&u.ID, &u.Name, &u.Username, &u.Version, &u.CreatedAt, &u.UpdatedAt)
		if err != nil {
			return nil, fmt.Errorf("批量插入 %q: %w", name, err)
		}
		users = append(users, u)
	}

	if err := tx.Commit(ctx); err != nil {
		return nil, fmt.Errorf("提交事务: %w", err)
	}
	return users, nil
}
