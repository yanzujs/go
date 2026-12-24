-- +goose Up
-- 商品分类模块：分类表 + 商品的可选分类外键。
-- category_id 为 NULL 表示“未分类”，已有商品迁移后保持未分类。
create table if not exists categories (
	id         bigserial primary key,
	name       text not null,
	version    bigint not null default 1,
	created_at timestamptz not null default now(),
	updated_at timestamptz not null default now()
);

create unique index if not exists categories_name_key on categories (name);

alter table products add column if not exists category_id bigint references categories(id);
create index if not exists products_category_id_idx on products (category_id);

-- +goose Down
drop index if exists products_category_id_idx;
alter table products drop column if exists category_id;
drop table if exists categories;
