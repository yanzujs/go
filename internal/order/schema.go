package order

import (
	"context"
	"fmt"
)

// 每条语句单独执行：pgx 默认走扩展协议，一次 Exec 只能带一条。
var schemaStatements = []string{
	`CREATE TABLE IF NOT EXISTS orders (
		id          BIGSERIAL PRIMARY KEY,
		user_id     BIGINT NOT NULL REFERENCES users(id),
		total_cents BIGINT NOT NULL CHECK (total_cents >= 0),
		status      TEXT NOT NULL DEFAULT 'created' CHECK (status IN ('created', 'cancelled')),
		created_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
		updated_at  TIMESTAMPTZ NOT NULL DEFAULT now()
	)`,
	`CREATE TABLE IF NOT EXISTS order_items (
		id               BIGSERIAL PRIMARY KEY,
		order_id         BIGINT NOT NULL REFERENCES orders(id) ON DELETE CASCADE,
		product_id       BIGINT NOT NULL REFERENCES products(id),
		product_name     TEXT NOT NULL,
		unit_price_cents BIGINT NOT NULL CHECK (unit_price_cents >= 0),
		quantity         INT NOT NULL CHECK (quantity > 0)
	)`,
	`CREATE INDEX IF NOT EXISTS order_items_order_id_idx ON order_items(order_id)`,
	`CREATE INDEX IF NOT EXISTS orders_user_id_idx ON orders(user_id)`,
}

func (r *Repo) EnsureSchema(ctx context.Context) error {
	for _, stmt := range schemaStatements {
		if _, err := r.q.Exec(ctx, stmt); err != nil {
			return fmt.Errorf("初始化订单表: %w", err)
		}
	}
	return nil
}
