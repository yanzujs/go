-- +goose Up
-- 订单履约：paid → shipped → completed。
-- 发货记录物流单号和发货时间，确认收货记录完成时间。
alter table orders drop constraint if exists orders_status_check;
alter table orders add constraint orders_status_check
	check (status in ('created', 'paid', 'shipped', 'completed', 'cancelled'));

alter table orders add column if not exists tracking_no text;
alter table orders add column if not exists shipped_at timestamptz;
alter table orders add column if not exists completed_at timestamptz;

-- 订单操作轨迹：谁在什么时候把订单推进到了什么状态。
create table if not exists order_events (
	id            bigserial primary key,
	order_id      bigint not null references orders(id) on delete cascade,
	action        text not null check (action in ('created', 'paid', 'shipped', 'completed', 'cancelled')),
	actor_user_id bigint references users(id),
	note          text not null default '',
	created_at    timestamptz not null default now()
);
create index if not exists order_events_order_id_idx on order_events(order_id);

-- 给已有订单补上可推断的历史事件，老订单打开也能看到轨迹。
insert into order_events (order_id, action, actor_user_id, note, created_at)
select o.id, 'created', o.user_id, '', o.created_at
from orders o
where not exists (select 1 from order_events e where e.order_id = o.id);

insert into order_events (order_id, action, actor_user_id, note, created_at)
select o.id, 'paid', o.user_id, '', o.updated_at
from orders o
where o.status in ('paid', 'shipped', 'completed')
  and not exists (select 1 from order_events e where e.order_id = o.id and e.action = 'paid');

insert into order_events (order_id, action, actor_user_id, note, created_at)
select o.id, 'cancelled', o.user_id, '', o.updated_at
from orders o
where o.status = 'cancelled'
  and not exists (select 1 from order_events e where e.order_id = o.id and e.action = 'cancelled');

-- +goose Down
drop table if exists order_events;
alter table orders drop column if exists completed_at;
alter table orders drop column if exists shipped_at;
alter table orders drop column if exists tracking_no;
-- 先把新增状态折回 paid，否则旧的三态约束加不回去。
update orders set status = 'paid' where status in ('shipped', 'completed');
alter table orders drop constraint if exists orders_status_check;
alter table orders add constraint orders_status_check
	check (status in ('created', 'paid', 'cancelled'));
