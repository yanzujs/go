-- name: GetProduct :one
select * from products
where id = $1;

-- name: GetProductVersion :one
select version from products
where id = $1;

-- name: GetProductStockInfo :one
select name, status, stock from products
where id = $1;

-- name: CountProducts :one
select count(*) from products
where name ilike sqlc.arg('pattern')::text escape '\'
	and (sqlc.arg('category_id')::bigint = 0 or category_id = sqlc.arg('category_id')::bigint);

-- name: ListProducts :many
select * from products
where name ilike sqlc.arg('pattern')::text escape '\'
	and (sqlc.arg('category_id')::bigint = 0 or category_id = sqlc.arg('category_id')::bigint)
order by
	case when sqlc.arg('sort_by')::text = 'id' and sqlc.arg('sort_dir')::text = 'asc' then id end asc,
	case when sqlc.arg('sort_by')::text = 'id' and sqlc.arg('sort_dir')::text = 'desc' then id end desc,
	case when sqlc.arg('sort_by')::text = 'name' and sqlc.arg('sort_dir')::text = 'asc' then name end asc,
	case when sqlc.arg('sort_by')::text = 'name' and sqlc.arg('sort_dir')::text = 'desc' then name end desc,
	case when sqlc.arg('sort_by')::text = 'price_cents' and sqlc.arg('sort_dir')::text = 'asc' then price_cents end asc,
	case when sqlc.arg('sort_by')::text = 'price_cents' and sqlc.arg('sort_dir')::text = 'desc' then price_cents end desc,
	case when sqlc.arg('sort_by')::text = 'stock' and sqlc.arg('sort_dir')::text = 'asc' then stock end asc,
	case when sqlc.arg('sort_by')::text = 'stock' and sqlc.arg('sort_dir')::text = 'desc' then stock end desc,
	case when sqlc.arg('sort_by')::text = 'status' and sqlc.arg('sort_dir')::text = 'asc' then status end asc,
	case when sqlc.arg('sort_by')::text = 'status' and sqlc.arg('sort_dir')::text = 'desc' then status end desc,
	case when sqlc.arg('sort_by')::text = 'created_at' and sqlc.arg('sort_dir')::text = 'asc' then created_at end asc,
	case when sqlc.arg('sort_by')::text = 'created_at' and sqlc.arg('sort_dir')::text = 'desc' then created_at end desc,
	case when sqlc.arg('sort_by')::text = 'updated_at' and sqlc.arg('sort_dir')::text = 'asc' then updated_at end asc,
	case when sqlc.arg('sort_by')::text = 'updated_at' and sqlc.arg('sort_dir')::text = 'desc' then updated_at end desc,
	id asc
limit sqlc.arg('limit')::bigint offset sqlc.arg('offset')::bigint;

-- name: CreateProduct :one
insert into products (name, price_cents, stock, category_id)
values (sqlc.arg('name')::text, sqlc.arg('price_cents')::bigint, sqlc.arg('stock')::integer,
	sqlc.narg('category_id')::bigint)
returning *;

-- name: UpdateProduct :one
update products set
	name        = coalesce(sqlc.narg('name')::text, name),
	price_cents = coalesce(sqlc.narg('price_cents')::bigint, price_cents),
	stock       = coalesce(sqlc.narg('stock')::integer, stock),
	status      = coalesce(sqlc.narg('status')::text, status),
	category_id = case
		when sqlc.arg('category_id')::bigint > 0 then sqlc.arg('category_id')::bigint
		when sqlc.arg('category_id')::bigint = 0 then null
		else category_id
	end,
	version     = version + 1,
	updated_at  = now()
where id = sqlc.arg('id') and version = sqlc.arg('version')
returning *;

-- name: DeleteProduct :execrows
delete from products
where id = sqlc.arg('id');

-- name: DecreaseStock :one
update products
set stock = stock - sqlc.arg('qty')::integer, version = version + 1, updated_at = now()
where id = sqlc.arg('id') and status = 'on_sale' and stock >= sqlc.arg('qty')::integer
returning *;

-- name: IncreaseStock :execrows
update products
set stock = stock + sqlc.arg('qty')::integer, version = version + 1, updated_at = now()
where id = sqlc.arg('id');
