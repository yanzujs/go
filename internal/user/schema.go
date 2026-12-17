package user

import "context"

// Schema 是该域的表结构。
// 小项目放这里够用；字段一多就该换成 golang-migrate / goose 之类的迁移文件。
const Schema = `
CREATE TABLE IF NOT EXISTS users (
	id         BIGSERIAL PRIMARY KEY,
	name       TEXT NOT NULL,
	version    BIGINT NOT NULL DEFAULT 1,
	created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
	updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
)`

// schemaPatches 处理"表已经存在、但缺新列"的老库。
// CREATE TABLE IF NOT EXISTS 不会补字段，所以单独执行 ALTER。
// 每条都必须能重复执行；pgx 默认走扩展协议，一次 Exec 只能带一条语句，
// 所以这里用切片，逐条执行。
var schemaPatches = []string{
	`ALTER TABLE users
		ADD COLUMN IF NOT EXISTS updated_at TIMESTAMPTZ NOT NULL DEFAULT now()`,
	`ALTER TABLE users
		ADD COLUMN IF NOT EXISTS version BIGINT NOT NULL DEFAULT 1`,
	// 登录相关：username 为空的用户不能登录，所以老数据不用回填。
	`ALTER TABLE users
		ADD COLUMN IF NOT EXISTS username TEXT`,
	`ALTER TABLE users
		ADD COLUMN IF NOT EXISTS password_hash TEXT`,
	// 单会话：记录该用户当前唯一有效的登录会话（对应 token 的 jti）。
	// 再次登录会覆盖旧值，旧 token 的 jti 对不上就被 RequireAuth 拒绝。
	`ALTER TABLE users
		ADD COLUMN IF NOT EXISTS active_session_id TEXT`,
	// Postgres 的唯一索引允许多个 NULL，正好满足"大多数用户没有登录名"。
	`CREATE UNIQUE INDEX IF NOT EXISTS users_username_key ON users (username)`,
}

// EnsureSchema 可重复执行，所以每次启动跑一遍没问题。
func (r *Repo) EnsureSchema(ctx context.Context) error {
	if _, err := r.pool.Exec(ctx, Schema); err != nil {
		return err
	}
	for _, q := range schemaPatches {
		if _, err := r.pool.Exec(ctx, q); err != nil {
			return err
		}
	}
	return nil
}
