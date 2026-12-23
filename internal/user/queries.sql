-- name: GetUser :one
SELECT * FROM users
WHERE id = $1;

-- name: GetUserByUsername :one
SELECT * FROM users
WHERE username = sqlc.arg('username')::text;

-- name: GetUserVersion :one
SELECT version FROM users
WHERE id = $1;

-- name: CountUsers :one
SELECT COUNT(*) FROM users
WHERE name ILIKE sqlc.arg('pattern')::text ESCAPE '\';

-- name: ListUsers :many
SELECT * FROM users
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

-- name: CreateUser :one
INSERT INTO users (name)
VALUES (sqlc.arg('name'))
RETURNING *;

-- name: CreateCredentialUser :one
INSERT INTO users (name, username, password_hash, role)
VALUES (sqlc.arg('name')::text, sqlc.arg('username')::text, sqlc.arg('password_hash')::text, sqlc.arg('role')::text)
RETURNING *;

-- name: UpdateUser :one
UPDATE users
SET name = sqlc.arg('name'), version = version + 1, updated_at = now()
WHERE id = sqlc.arg('id') AND version = sqlc.arg('version')
RETURNING *;

-- name: DeleteUser :execrows
DELETE FROM users
WHERE id = sqlc.arg('id');

-- name: UpsertCredential :execrows
INSERT INTO users (name, username, password_hash, role)
VALUES (sqlc.arg('name')::text, sqlc.arg('username')::text, sqlc.arg('password_hash')::text, sqlc.arg('role')::text)
ON CONFLICT (username) DO NOTHING;

-- name: EnsureRole :execrows
UPDATE users
SET role = sqlc.arg('role')
WHERE username = sqlc.arg('username')::text;

-- name: SetActiveSession :execrows
UPDATE users
SET active_session_id = sqlc.arg('session_id')::text
WHERE id = sqlc.arg('id');

-- name: IsSessionActive :one
SELECT EXISTS (
	SELECT 1 FROM users
	WHERE id = sqlc.arg('id') AND active_session_id = sqlc.arg('session_id')::text
);

-- name: CountLoginAdmins :one
SELECT COUNT(*) FROM users
WHERE role = 'admin' AND username IS NOT NULL AND password_hash IS NOT NULL;

-- name: GetUserRole :one
SELECT role FROM users
WHERE id = $1;

-- name: UpdateUserRole :one
UPDATE users
SET role = sqlc.arg('role')::text, version = version + 1, updated_at = now()
WHERE id = sqlc.arg('id') AND version = sqlc.arg('version')
RETURNING *;
