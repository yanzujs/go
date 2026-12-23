-- name: GetCategory :one
SELECT * FROM categories
WHERE id = $1;

-- name: GetCategoryVersion :one
SELECT version FROM categories
WHERE id = $1;

-- name: CountCategories :one
SELECT COUNT(*) FROM categories
WHERE name ILIKE sqlc.arg('pattern')::text ESCAPE '\';

-- name: ListCategories :many
SELECT * FROM categories
WHERE name ILIKE sqlc.arg('pattern')::text ESCAPE '\'
ORDER BY
	CASE WHEN sqlc.arg('sort_by')::text = 'id' AND sqlc.arg('sort_dir')::text = 'asc' THEN id END ASC,
	CASE WHEN sqlc.arg('sort_by')::text = 'id' AND sqlc.arg('sort_dir')::text = 'desc' THEN id END DESC,
	CASE WHEN sqlc.arg('sort_by')::text = 'name' AND sqlc.arg('sort_dir')::text = 'asc' THEN name END ASC,
	CASE WHEN sqlc.arg('sort_by')::text = 'name' AND sqlc.arg('sort_dir')::text = 'desc' THEN name END DESC,
	CASE WHEN sqlc.arg('sort_by')::text = 'created_at' AND sqlc.arg('sort_dir')::text = 'asc' THEN created_at END ASC,
	CASE WHEN sqlc.arg('sort_by')::text = 'created_at' AND sqlc.arg('sort_dir')::text = 'desc' THEN created_at END DESC,
	CASE WHEN sqlc.arg('sort_by')::text = 'updated_at' AND sqlc.arg('sort_dir')::text = 'asc' THEN updated_at END ASC,
	CASE WHEN sqlc.arg('sort_by')::text = 'updated_at' AND sqlc.arg('sort_dir')::text = 'desc' THEN updated_at END DESC,
	id ASC
LIMIT sqlc.arg('limit')::bigint OFFSET sqlc.arg('offset')::bigint;

-- name: CreateCategory :one
INSERT INTO categories (name)
VALUES (sqlc.arg('name')::text)
RETURNING *;

-- name: UpdateCategory :one
UPDATE categories SET
	name       = sqlc.arg('name')::text,
	version    = version + 1,
	updated_at = now()
WHERE id = sqlc.arg('id') AND version = sqlc.arg('version')
RETURNING *;

-- name: DeleteCategory :execrows
DELETE FROM categories
WHERE id = sqlc.arg('id');
