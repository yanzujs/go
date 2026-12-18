-- name: CreateOrder :one
INSERT INTO orders (user_id, total_cents, idempotency_key)
VALUES (sqlc.arg('user_id'), sqlc.arg('total_cents'), sqlc.narg('idempotency_key'))
ON CONFLICT (user_id, idempotency_key) DO NOTHING
RETURNING *;

-- name: GetOrder :one
SELECT * FROM orders
WHERE id = $1;

-- name: GetOrderItems :many
SELECT product_id, product_name, unit_price_cents, quantity
FROM order_items
WHERE order_id = $1
ORDER BY id;

-- name: GetOrderIDByIdempotencyKey :one
SELECT id FROM orders
WHERE user_id = sqlc.arg('user_id') AND idempotency_key = sqlc.arg('idempotency_key')::text;

-- name: UpdateOrderStatus :one
UPDATE orders
SET status = sqlc.arg('status'), updated_at = now()
WHERE id = sqlc.arg('id') AND status = sqlc.arg('from_status')
RETURNING *;

-- name: GetOrderStatus :one
SELECT status FROM orders
WHERE id = $1;

-- name: CountOrders :one
SELECT COUNT(*) FROM orders
WHERE (sqlc.arg('user_id')::bigint = 0 OR user_id = sqlc.arg('user_id')::bigint);

-- name: ListOrders :many
SELECT * FROM orders
WHERE (sqlc.arg('user_id')::bigint = 0 OR user_id = sqlc.arg('user_id')::bigint)
ORDER BY
	CASE WHEN sqlc.arg('sort_by')::text = 'id' AND sqlc.arg('sort_dir')::text = 'asc' THEN id END ASC,
	CASE WHEN sqlc.arg('sort_by')::text = 'id' AND sqlc.arg('sort_dir')::text = 'desc' THEN id END DESC,
	CASE WHEN sqlc.arg('sort_by')::text = 'total_cents' AND sqlc.arg('sort_dir')::text = 'asc' THEN total_cents END ASC,
	CASE WHEN sqlc.arg('sort_by')::text = 'total_cents' AND sqlc.arg('sort_dir')::text = 'desc' THEN total_cents END DESC,
	CASE WHEN sqlc.arg('sort_by')::text = 'status' AND sqlc.arg('sort_dir')::text = 'asc' THEN status END ASC,
	CASE WHEN sqlc.arg('sort_by')::text = 'status' AND sqlc.arg('sort_dir')::text = 'desc' THEN status END DESC,
	CASE WHEN sqlc.arg('sort_by')::text = 'created_at' AND sqlc.arg('sort_dir')::text = 'asc' THEN created_at END ASC,
	CASE WHEN sqlc.arg('sort_by')::text = 'created_at' AND sqlc.arg('sort_dir')::text = 'desc' THEN created_at END DESC,
	CASE WHEN sqlc.arg('sort_by')::text = 'updated_at' AND sqlc.arg('sort_dir')::text = 'asc' THEN updated_at END ASC,
	CASE WHEN sqlc.arg('sort_by')::text = 'updated_at' AND sqlc.arg('sort_dir')::text = 'desc' THEN updated_at END DESC,
	id ASC
LIMIT sqlc.arg('limit')::bigint OFFSET sqlc.arg('offset')::bigint;

-- name: InsertOrderItem :exec
INSERT INTO order_items (order_id, product_id, product_name, unit_price_cents, quantity)
VALUES (sqlc.arg('order_id'), sqlc.arg('product_id'), sqlc.arg('product_name'), sqlc.arg('unit_price_cents')::bigint, sqlc.arg('quantity')::integer);
