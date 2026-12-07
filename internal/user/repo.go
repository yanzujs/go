package user

import (
	"context"
	"errors"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

const (
	userColumns = `id, name, created_at, updated_at`
	insertUser  = `INSERT INTO users (name) VALUES ($1) RETURNING ` + userColumns
)

// Repo 只负责和数据库打交道：拼 SQL、扫描结果。它不认识 HTTP，也不 import gin。
type Repo struct {
	pool *pgxpool.Pool
}

func NewRepo(pool *pgxpool.Pool) *Repo {
	return &Repo{pool: pool}
}

// likePattern 把用户输入转成 ILIKE 模式，并转义 % _ \，避免它们被当成通配符。
func likePattern(q string) string {
	r := strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`)
	return "%" + r.Replace(q) + "%"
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
	pattern := likePattern(f.Query)

	var total int
	if err := r.pool.QueryRow(ctx,
		`SELECT COUNT(*) FROM users WHERE name ILIKE $1 ESCAPE '\'`, pattern,
	).Scan(&total); err != nil {
		return nil, 0, err
	}

	query := `SELECT ` + userColumns + ` FROM users WHERE name ILIKE $1 ESCAPE '\' ORDER BY ` +
		orderClause(f.SortBy, f.Order) + ` LIMIT $2 OFFSET $3`
	rows, err := r.pool.Query(ctx, query, pattern, f.Limit, f.Offset)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()

	users := make([]User, 0, f.Limit)
	for rows.Next() {
		var u User
		if err := rows.Scan(&u.ID, &u.Name, &u.CreatedAt, &u.UpdatedAt); err != nil {
			return nil, 0, err
		}
		users = append(users, u)
	}
	// 遍历结束后一定要检查 rows.Err()，否则会漏掉中途的错误
	if err := rows.Err(); err != nil {
		return nil, 0, err
	}
	return users, total, nil
}

func (r *Repo) Get(ctx context.Context, id int64) (*User, error) {
	var u User
	err := r.pool.QueryRow(ctx,
		`SELECT `+userColumns+` FROM users WHERE id = $1`, id,
	).Scan(&u.ID, &u.Name, &u.CreatedAt, &u.UpdatedAt)

	// "查无此人"是业务语义，翻译成领域错误再往上抛
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return &u, nil
}

func (r *Repo) Create(ctx context.Context, name string) (*User, error) {
	var u User
	err := r.pool.QueryRow(ctx, insertUser, name).
		Scan(&u.ID, &u.Name, &u.CreatedAt, &u.UpdatedAt)
	if err != nil {
		return nil, err
	}
	return &u, nil
}

func (r *Repo) Update(ctx context.Context, id int64, name string) (*User, error) {
	var u User
	err := r.pool.QueryRow(ctx,
		`UPDATE users SET name = $1, updated_at = now() WHERE id = $2 RETURNING `+userColumns,
		name, id,
	).Scan(&u.ID, &u.Name, &u.CreatedAt, &u.UpdatedAt)

	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return &u, nil
}

func (r *Repo) Delete(ctx context.Context, id int64) error {
	tag, err := r.pool.Exec(ctx, `DELETE FROM users WHERE id = $1`, id)
	if err != nil {
		return err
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
		return nil, err
	}
	// Commit 之后再 Rollback 会返回 ErrTxClosed，忽略即可；
	// 这个 defer 保证任何提前 return 都会回滚，不会留下半截数据。
	defer func() { _ = tx.Rollback(ctx) }()

	users := make([]User, 0, len(names))
	for _, name := range names {
		var u User
		err := tx.QueryRow(ctx, insertUser, name).
			Scan(&u.ID, &u.Name, &u.CreatedAt, &u.UpdatedAt)
		if err != nil {
			return nil, err
		}
		users = append(users, u)
	}

	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}
	return users, nil
}
