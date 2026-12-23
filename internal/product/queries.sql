-- name: GetProduct :one
SELECT * FROM products
WHERE id = $1;

-- name: GetProductVersion :one
SELECT version FROM products
WHERE id = $1;

-- name: GetProductStockInfo :one
SELECT name, status, stock FROM products
WHERE id = $1;

-- name: CountProducts :one
SELECT COUNT(*) FROM products
WHERE name ILIKE sqlc.arg('pattern')::text ESCAPE '\'
	AND (sqlc.arg('category_id')::bigint = 0 OR category_id = sqlc.arg('category_id')::bigint);

-- name: ListProducts :many
SELECT * FROM products
WHERE name ILIKE sqlc.arg('pattern')::text ESCAPE '\'
	AND (sqlc.arg('category_id')::bigint = 0 OR category_id = sqlc.arg('category_id')::bigint)
ORDER BY
	CASE WHEN sqlc.arg('sort_by')::text = 'id' AND sqlc.arg('sort_dir')::text = 'asc' THEN id END ASC,
	CASE WHEN sqlc.arg('sort_by')::text = 'id' AND sqlc.arg('sort_dir')::text = 'desc' THEN id END DESC,
	CASE WHEN sqlc.arg('sort_by')::text = 'name' AND sqlc.arg('sort_dir')::text = 'asc' THEN name END ASC,
	CASE WHEN sqlc.arg('sort_by')::text = 'name' AND sqlc.arg('sort_dir')::text = 'desc' THEN name END DESC,
	CASE WHEN sqlc.arg('sort_by')::text = 'price_cents' AND sqlc.arg('sort_dir')::text = 'asc' THEN price_cents END ASC,
	CASE WHEN sqlc.arg('sort_by')::text = 'price_cents' AND sqlc.arg('sort_dir')::text = 'desc' THEN price_cents END DESC,
	CASE WHEN sqlc.arg('sort_by')::text = 'stock' AND sqlc.arg('sort_dir')::text = 'asc' THEN stock END ASC,
	CASE WHEN sqlc.arg('sort_by')::text = 'stock' AND sqlc.arg('sort_dir')::text = 'desc' THEN stock END DESC,
	CASE WHEN sqlc.arg('sort_by')::text = 'status' AND sqlc.arg('sort_dir')::text = 'asc' THEN status END ASC,
	CASE WHEN sqlc.arg('sort_by')::text = 'status' AND sqlc.arg('sort_dir')::text = 'desc' THEN status END DESC,
	CASE WHEN sqlc.arg('sort_by')::text = 'created_at' AND sqlc.arg('sort_dir')::text = 'asc' THEN created_at END ASC,
	CASE WHEN sqlc.arg('sort_by')::text = 'created_at' AND sqlc.arg('sort_dir')::text = 'desc' THEN created_at END DESC,
	CASE WHEN sqlc.arg('sort_by')::text = 'updated_at' AND sqlc.arg('sort_dir')::text = 'asc' THEN updated_at END ASC,
	CASE WHEN sqlc.arg('sort_by')::text = 'updated_at' AND sqlc.arg('sort_dir')::text = 'desc' THEN updated_at END DESC,
	id ASC
LIMIT sqlc.arg('limit')::bigint OFFSET sqlc.arg('offset')::bigint;

-- name: CreateProduct :one
INSERT INTO products (name, price_cents, stock, category_id)
VALUES (sqlc.arg('name')::text, sqlc.arg('price_cents')::bigint, sqlc.arg('stock')::integer,
	sqlc.narg('category_id')::bigint)
RETURNING *;

-- name: UpdateProduct :one
UPDATE products SET
	name        = COALESCE(sqlc.narg('name')::text, name),
	price_cents = COALESCE(sqlc.narg('price_cents')::bigint, price_cents),
	stock       = COALESCE(sqlc.narg('stock')::integer, stock),
	status      = COALESCE(sqlc.narg('status')::text, status),
	category_id = CASE
		WHEN sqlc.arg('category_id')::bigint > 0 THEN sqlc.arg('category_id')::bigint
		WHEN sqlc.arg('category_id')::bigint = 0 THEN NULL
		ELSE category_id
	END,
	version     = version + 1,
	updated_at  = now()
WHERE id = sqlc.arg('id') AND version = sqlc.arg('version')
RETURNING *;

-- name: DeleteProduct :execrows
DELETE FROM products
WHERE id = sqlc.arg('id');

-- name: DecreaseStock :one
UPDATE products
SET stock = stock - sqlc.arg('qty')::integer, version = version + 1, updated_at = now()
WHERE id = sqlc.arg('id') AND status = 'on_sale' AND stock >= sqlc.arg('qty')::integer
RETURNING *;

-- name: IncreaseStock :execrows
UPDATE products
SET stock = stock + sqlc.arg('qty')::integer, version = version + 1, updated_at = now()
WHERE id = sqlc.arg('id');
