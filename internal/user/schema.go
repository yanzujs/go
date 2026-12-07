package user

import "context"

// Schema 是该域的表结构。
// 小项目放这里够用；字段一多就该换成 golang-migrate / goose 之类的迁移文件。
const Schema = `
CREATE TABLE IF NOT EXISTS users (
	id         BIGSERIAL PRIMARY KEY,
	name       TEXT NOT NULL,
	created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
	updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
)`

// schemaPatch 处理"表已经存在、但缺新列"的老库。
// CREATE TABLE IF NOT EXISTS 不会补字段，所以单独执行一次 ALTER。
const schemaPatch = `
ALTER TABLE users
	ADD COLUMN IF NOT EXISTS updated_at TIMESTAMPTZ NOT NULL DEFAULT now()`

// EnsureSchema 可重复执行，所以每次启动跑一遍没问题。
func (r *Repo) EnsureSchema(ctx context.Context) error {
	if _, err := r.pool.Exec(ctx, Schema); err != nil {
		return err
	}
	if _, err := r.pool.Exec(ctx, schemaPatch); err != nil {
		return err
	}
	return nil
}
