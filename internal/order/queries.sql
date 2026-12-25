-- name: CreateOrder :one
insert into orders (user_id, total_cents, idempotency_key)
values (sqlc.arg('user_id'), sqlc.arg('total_cents'), sqlc.narg('idempotency_key'))
on conflict (user_id, idempotency_key) do nothing
returning *;

-- name: GetOrder :one
select * from orders
where id = $1;

-- name: GetOrderItems :many
select product_id, product_name, unit_price_cents, quantity
from order_items
where order_id = $1
order by id;

-- name: GetOrderIDByIdempotencyKey :one
select id from orders
where user_id = sqlc.arg('user_id') and idempotency_key = sqlc.arg('idempotency_key')::text;

-- name: UpdateOrderStatus :one
update orders
set status = sqlc.arg('status'), updated_at = now()
where id = sqlc.arg('id') and status = sqlc.arg('from_status')
returning *;

-- name: GetOrderStatus :one
select status from orders
where id = $1;

-- name: CountOrders :one
select count(*) from orders
where (sqlc.arg('user_id')::bigint = 0 or user_id = sqlc.arg('user_id')::bigint);

-- name: ListOrders :many
select * from orders
where (sqlc.arg('user_id')::bigint = 0 or user_id = sqlc.arg('user_id')::bigint)
order by
	case when sqlc.arg('sort_by')::text = 'id' and sqlc.arg('sort_dir')::text = 'asc' then id end asc,
	case when sqlc.arg('sort_by')::text = 'id' and sqlc.arg('sort_dir')::text = 'desc' then id end desc,
	case when sqlc.arg('sort_by')::text = 'total_cents' and sqlc.arg('sort_dir')::text = 'asc' then total_cents end asc,
	case when sqlc.arg('sort_by')::text = 'total_cents' and sqlc.arg('sort_dir')::text = 'desc' then total_cents end desc,
	case when sqlc.arg('sort_by')::text = 'status' and sqlc.arg('sort_dir')::text = 'asc' then status end asc,
	case when sqlc.arg('sort_by')::text = 'status' and sqlc.arg('sort_dir')::text = 'desc' then status end desc,
	case when sqlc.arg('sort_by')::text = 'created_at' and sqlc.arg('sort_dir')::text = 'asc' then created_at end asc,
	case when sqlc.arg('sort_by')::text = 'created_at' and sqlc.arg('sort_dir')::text = 'desc' then created_at end desc,
	case when sqlc.arg('sort_by')::text = 'updated_at' and sqlc.arg('sort_dir')::text = 'asc' then updated_at end asc,
	case when sqlc.arg('sort_by')::text = 'updated_at' and sqlc.arg('sort_dir')::text = 'desc' then updated_at end desc,
	id asc
limit sqlc.arg('limit')::bigint offset sqlc.arg('offset')::bigint;

-- name: InsertOrderItem :exec
insert into order_items (order_id, product_id, product_name, unit_price_cents, quantity)
values (sqlc.arg('order_id'), sqlc.arg('product_id'), sqlc.arg('product_name'), sqlc.arg('unit_price_cents')::bigint, sqlc.arg('quantity')::integer);

-- name: ShipOrder :one
update orders
set status = 'shipped',
	tracking_no = sqlc.arg('tracking_no')::text,
	shipped_at = now(),
	updated_at = now()
where id = sqlc.arg('id') and status = 'paid'
returning *;

-- name: CompleteOrder :one
update orders
set status = 'completed',
	completed_at = now(),
	updated_at = now()
where id = sqlc.arg('id') and status = 'shipped'
returning *;

-- name: RefundOrder :one
update orders
set status = 'refunded', updated_at = now()
where id = sqlc.arg('id') and status in ('paid', 'shipped', 'completed')
returning *;

-- name: InsertOrderEvent :exec
insert into order_events (order_id, action, actor_user_id, note)
values (sqlc.arg('order_id'), sqlc.arg('action')::text, sqlc.narg('actor_user_id'), sqlc.arg('note')::text);

-- name: GetOrderEvents :many
select id, order_id, action, actor_user_id, note, created_at
from order_events
where order_id = $1
order by id;
