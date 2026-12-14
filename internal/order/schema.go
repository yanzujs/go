package order

import (
	"context"
	"fmt"
)

// 每条语句单独执行：pgx 默认走扩展协议，一次 Exec 只能带一条。
var schemaStatements = []string{
	`CREATE TABLE IF NOT EXISTS orders (
		id              BIGSERIAL PRIMARY KEY,
		user_id         BIGINT NOT NULL REFERENCES users(id),
		total_cents     BIGINT NOT NULL CHECK (total_cents >= 0),
		status          TEXT NOT NULL DEFAULT 'created' CHECK (status IN ('created', 'paid', 'cancelled')),
		idempotency_key TEXT,
		created_at      TIMESTAMPTZ NOT NULL DEFAULT now(),
		updated_at      TIMESTAMPTZ NOT NULL DEFAULT now()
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

	// ---- 以下处理"老库已经有 orders 表"的情况，每条都必须可重复执行 ----
	`ALTER TABLE orders ADD COLUMN IF NOT EXISTS idempotency_key TEXT`,
	// CHECK 约束不能就地修改，只能删了重建。约束名是 Postgres 按
	// "表名_列名_check" 自动生成的，所以这里写死 orders_status_check。
	`ALTER TABLE orders DROP CONSTRAINT IF EXISTS orders_status_check`,
	`ALTER TABLE orders ADD CONSTRAINT orders_status_check
		CHECK (status IN ('created', 'paid', 'cancelled'))`,
	// 幂等键按用户隔离；NULL 在唯一索引里互不冲突，所以不带键的请求不受影响。
	`CREATE UNIQUE INDEX IF NOT EXISTS orders_idempotency_key_key
		ON orders (user_id, idempotency_key)`,
}

func (r *Repo) EnsureSchema(ctx context.Context) error {
	for _, stmt := range schemaStatements {
		if _, err := r.q.Exec(ctx, stmt); err != nil {
			return fmt.Errorf("初始化订单表: %w", err)
		}
	}
	return nil
}
