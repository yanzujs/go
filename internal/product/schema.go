package product

import "context"

// Schema 是该域的表结构。每个 domain 自己管自己的 DDL，main 按依赖顺序调用。
const Schema = `
CREATE TABLE IF NOT EXISTS products (
	id          BIGSERIAL PRIMARY KEY,
	name        TEXT NOT NULL,
	price_cents BIGINT NOT NULL CHECK (price_cents >= 0),
	stock       INT NOT NULL CHECK (stock >= 0),
	status      TEXT NOT NULL DEFAULT 'on_sale' CHECK (status IN ('on_sale', 'off_shelf')),
	version     BIGINT NOT NULL DEFAULT 1,
	created_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
	updated_at  TIMESTAMPTZ NOT NULL DEFAULT now()
)`

// EnsureSchema 可重复执行，所以每次启动跑一遍没问题。
func (r *Repo) EnsureSchema(ctx context.Context) error {
	_, err := r.q.Exec(ctx, Schema)
	return err
}
