-- +goose Up
-- 商品评价：订单确认收货（completed）后，买家可以对订单里的每种商品评价一次。
-- 评分 1–5 星；status=published 才会出现在商品评价列表和评分汇总里，hidden 只有管理员和作者能看到。
create table if not exists product_reviews (
	id          bigserial primary key,
	order_id    bigint not null references orders(id) on delete cascade,
	product_id  bigint not null references products(id),
	user_id     bigint not null references users(id),
	rating      integer not null check (rating between 1 and 5),
	content     text not null,
	status      text not null default 'published' check (status in ('published', 'hidden')),
	admin_reply text not null default '',
	replied_by  bigint references users(id),
	replied_at  timestamptz,
	created_at  timestamptz not null default now(),
	updated_at  timestamptz not null default now(),
	unique (order_id, product_id)
);

create index if not exists product_reviews_product_id_idx on product_reviews(product_id);
create index if not exists product_reviews_user_id_idx on product_reviews(user_id);
create index if not exists product_reviews_order_id_idx on product_reviews(order_id);

-- +goose Down
drop table if exists product_reviews;
