-- name: GetCategory :one
select * from categories
where id = $1;

-- name: GetCategoryVersion :one
select version from categories
where id = $1;

-- name: CountCategories :one
select count(*) from categories
where name ilike sqlc.arg('pattern')::text escape '\';

-- name: ListCategories :many
select * from categories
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

-- name: CreateCategory :one
insert into categories (name)
values (sqlc.arg('name')::text)
returning *;

-- name: UpdateCategory :one
update categories set
	name       = sqlc.arg('name')::text,
	version    = version + 1,
	updated_at = now()
where id = sqlc.arg('id') and version = sqlc.arg('version')
returning *;

-- name: DeleteCategory :execrows
delete from categories
where id = sqlc.arg('id');
