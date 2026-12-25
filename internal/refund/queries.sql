-- name: CreateRefund :one
insert into refunds (order_id, user_id, amount_cents, reason)
select o.id, o.user_id, o.total_cents, sqlc.arg('reason')::text
from orders o
where o.id = sqlc.arg('order_id') and o.status in ('paid', 'shipped', 'completed')
returning *;

-- name: GetRefund :one
select * from refunds
where id = $1;

-- name: CountRefunds :one
select count(*) from refunds
where (sqlc.arg('user_id')::bigint = 0 or user_id = sqlc.arg('user_id')::bigint)
	and (sqlc.arg('order_id')::bigint = 0 or order_id = sqlc.arg('order_id')::bigint)
	and (sqlc.arg('status')::text = '' or status = sqlc.arg('status')::text);

-- name: ListRefunds :many
select * from refunds
where (sqlc.arg('user_id')::bigint = 0 or user_id = sqlc.arg('user_id')::bigint)
	and (sqlc.arg('order_id')::bigint = 0 or order_id = sqlc.arg('order_id')::bigint)
	and (sqlc.arg('status')::text = '' or status = sqlc.arg('status')::text)
order by
	case when sqlc.arg('sort_by')::text = 'id' and sqlc.arg('sort_dir')::text = 'asc' then id end asc,
	case when sqlc.arg('sort_by')::text = 'id' and sqlc.arg('sort_dir')::text = 'desc' then id end desc,
	case when sqlc.arg('sort_by')::text = 'amount_cents' and sqlc.arg('sort_dir')::text = 'asc' then amount_cents end asc,
	case when sqlc.arg('sort_by')::text = 'amount_cents' and sqlc.arg('sort_dir')::text = 'desc' then amount_cents end desc,
	case when sqlc.arg('sort_by')::text = 'status' and sqlc.arg('sort_dir')::text = 'asc' then status end asc,
	case when sqlc.arg('sort_by')::text = 'status' and sqlc.arg('sort_dir')::text = 'desc' then status end desc,
	case when sqlc.arg('sort_by')::text = 'created_at' and sqlc.arg('sort_dir')::text = 'asc' then created_at end asc,
	case when sqlc.arg('sort_by')::text = 'created_at' and sqlc.arg('sort_dir')::text = 'desc' then created_at end desc,
	case when sqlc.arg('sort_by')::text = 'updated_at' and sqlc.arg('sort_dir')::text = 'asc' then updated_at end asc,
	case when sqlc.arg('sort_by')::text = 'updated_at' and sqlc.arg('sort_dir')::text = 'desc' then updated_at end desc,
	id asc
limit sqlc.arg('limit')::bigint offset sqlc.arg('offset')::bigint;

-- name: UpdateRefundStatus :one
update refunds
set status = sqlc.arg('status')::text,
	admin_note = sqlc.arg('admin_note')::text,
	handled_by = sqlc.narg('handled_by'),
	handled_at = now(),
	updated_at = now()
where id = sqlc.arg('id') and status = 'pending'
returning *;
