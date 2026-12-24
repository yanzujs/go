-- +goose Up
-- 初始基线：把项目最初的建表语句和后续补丁合并成一份可重复执行的 DDL。
-- 已有的老库执行到这里时表已存在，CREATE TABLE IF NOT EXISTS 会跳过，
-- 下面的 ALTER ... IF NOT EXISTS 负责把老表补到当前结构。
create table if not exists users (
	id                bigserial primary key,
	name              text not null,
	username          text,
	password_hash     text,
	active_session_id text,
	role              text not null default 'user' check (role in ('user', 'admin')),
	version           bigint not null default 1,
	created_at        timestamptz not null default now(),
	updated_at        timestamptz not null default now()
);

alter table users add column if not exists username text;
alter table users add column if not exists password_hash text;
alter table users add column if not exists active_session_id text;
alter table users add column if not exists role text not null default 'user' check (role in ('user', 'admin'));
alter table users add column if not exists version bigint not null default 1;
alter table users add column if not exists updated_at timestamptz not null default now();
create unique index if not exists users_username_key on users (username);

create table if not exists products (
	id          bigserial primary key,
	name        text not null,
	price_cents bigint not null check (price_cents >= 0),
	stock       int not null check (stock >= 0),
	status      text not null default 'on_sale' check (status in ('on_sale', 'off_shelf')),
	version     bigint not null default 1,
	created_at  timestamptz not null default now(),
	updated_at  timestamptz not null default now()
);

create table if not exists orders (
	id              bigserial primary key,
	user_id         bigint not null references users(id),
	total_cents     bigint not null check (total_cents >= 0),
	status          text not null default 'created' check (status in ('created', 'paid', 'cancelled')),
	idempotency_key text,
	created_at      timestamptz not null default now(),
	updated_at      timestamptz not null default now()
);

create table if not exists order_items (
	id               bigserial primary key,
	order_id         bigint not null references orders(id) on delete cascade,
	product_id       bigint not null references products(id),
	product_name     text not null,
	unit_price_cents bigint not null check (unit_price_cents >= 0),
	quantity         int not null check (quantity > 0)
);

create index if not exists order_items_order_id_idx on order_items(order_id);
create index if not exists orders_user_id_idx on orders(user_id);

-- 老库的 orders.status 约束可能只有 ('created','cancelled')，重建为完整状态机。
alter table orders add column if not exists idempotency_key text;
alter table orders drop constraint if exists orders_status_check;
alter table orders add constraint orders_status_check
	check (status in ('created', 'paid', 'cancelled'));

create unique index if not exists orders_idempotency_key_key
	on orders (user_id, idempotency_key);

-- +goose Down
drop table if exists order_items;
drop table if exists orders;
drop table if exists products;
drop table if exists users;
