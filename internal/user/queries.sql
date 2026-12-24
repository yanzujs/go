-- name: GetUser :one
select * from users
where id = $1;

-- name: GetUserByUsername :one
select * from users
where username = sqlc.arg('username')::text;

-- name: GetUserVersion :one
select version from users
where id = $1;

-- name: CountUsers :one
select count(*) from users
where name ilike sqlc.arg('pattern')::text escape '\';

-- name: ListUsers :many
select * from users
where name ilike sqlc.arg('pattern')::text escape '\'
order by
	case when sqlc.arg('sort_by')::text = 'id' and sqlc.arg('sort_dir')::text = 'asc' then id end asc,
	case when sqlc.arg('sort_by')::text = 'id' and sqlc.arg('sort_dir')::text = 'desc' then id end desc,
	case when sqlc.arg('sort_by')::text = 'name' and sqlc.arg('sort_dir')::text = 'asc' then name end asc,
	case when sqlc.arg('sort_by')::text = 'name' and sqlc.arg('sort_dir')::text = 'desc' then name end desc,
	case when sqlc.arg('sort_by')::text = 'created_at' and sqlc.arg('sort_dir')::text = 'asc' then created_at end asc,
	case when sqlc.arg('sort_by')::text = 'created_at' and sqlc.arg('sort_dir')::text = 'desc' then created_at end desc,
	case when sqlc.arg('sort_by')::text = 'updated_at' and sqlc.arg('sort_dir')::text = 'asc' then updated_at end asc,
	case when sqlc.arg('sort_by')::text = 'updated_at' and sqlc.arg('sort_dir')::text = 'desc' then updated_at end desc,
	id asc
limit sqlc.arg('limit')::bigint offset sqlc.arg('offset')::bigint;

-- name: CreateUser :one
insert into users (name)
values (sqlc.arg('name'))
returning *;

-- name: CreateCredentialUser :one
insert into users (name, username, password_hash, role)
values (sqlc.arg('name')::text, sqlc.arg('username')::text, sqlc.arg('password_hash')::text, sqlc.arg('role')::text)
returning *;

-- name: UpdateUser :one
update users
set name = sqlc.arg('name'), version = version + 1, updated_at = now()
where id = sqlc.arg('id') and version = sqlc.arg('version')
returning *;

-- name: DeleteUser :execrows
delete from users
where id = sqlc.arg('id');

-- name: UpsertCredential :execrows
insert into users (name, username, password_hash, role)
values (sqlc.arg('name')::text, sqlc.arg('username')::text, sqlc.arg('password_hash')::text, sqlc.arg('role')::text)
on conflict (username) do nothing;

-- name: EnsureRole :execrows
update users
set role = sqlc.arg('role')
where username = sqlc.arg('username')::text;

-- name: SetActiveSession :execrows
update users
set active_session_id = sqlc.arg('session_id')::text
where id = sqlc.arg('id');

-- name: IsSessionActive :one
select exists (
	select 1 from users
	where id = sqlc.arg('id') and active_session_id = sqlc.arg('session_id')::text
);

-- name: CountLoginAdmins :one
select count(*) from users
where role = 'admin' and username is not null and password_hash is not null;

-- name: GetUserRole :one
select role from users
where id = $1;

-- name: UpdateUserRole :one
update users
set role = sqlc.arg('role')::text, version = version + 1, updated_at = now()
where id = sqlc.arg('id') and version = sqlc.arg('version')
returning *;
