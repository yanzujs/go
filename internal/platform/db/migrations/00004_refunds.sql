-- +goose Up
-- 售后退款：买家对已支付及之后的订单发起整单退款申请，管理员审核。
-- 审核通过后订单变为 refunded，并在同一事务里回补库存、记录一条 refunded 轨迹。
-- 待审核/已通过的申请每张订单最多一条（部分唯一索引）；被驳回或撤销后可以重新申请。
alter table orders drop constraint if exists orders_status_check;
alter table orders add constraint orders_status_check
	check (status in ('created', 'paid', 'shipped', 'completed', 'cancelled', 'refunded'));

alter table order_events drop constraint if exists order_events_action_check;
alter table order_events add constraint order_events_action_check
	check (action in ('created', 'paid', 'shipped', 'completed', 'cancelled', 'refunded'));

create table if not exists refunds (
	id           bigserial primary key,
	order_id     bigint not null references orders(id) on delete cascade,
	user_id      bigint not null references users(id),
	amount_cents bigint not null check (amount_cents >= 0),
	reason       text not null,
	status       text not null default 'pending' check (status in ('pending', 'approved', 'rejected', 'cancelled')),
	admin_note   text not null default '',
	handled_by   bigint references users(id),
	handled_at   timestamptz,
	created_at   timestamptz not null default now(),
	updated_at   timestamptz not null default now()
);

create index if not exists refunds_order_id_idx on refunds(order_id);
create index if not exists refunds_user_id_idx on refunds(user_id);
-- 同一订单最多一条进行中或已通过的退款申请；rejected/cancelled 不受限，可以重新申请。
create unique index if not exists refunds_active_order_uidx
	on refunds(order_id) where status in ('pending', 'approved');

-- +goose Down
drop table if exists refunds;

delete from order_events where action = 'refunded';
alter table order_events drop constraint if exists order_events_action_check;
alter table order_events add constraint order_events_action_check
	check (action in ('created', 'paid', 'shipped', 'completed', 'cancelled'));

-- 已退款的订单折回 paid，否则旧的 orders_status_check 加不回去。
update orders set status = 'paid' where status = 'refunded';
alter table orders drop constraint if exists orders_status_check;
alter table orders add constraint orders_status_check
	check (status in ('created', 'paid', 'shipped', 'completed', 'cancelled'));
