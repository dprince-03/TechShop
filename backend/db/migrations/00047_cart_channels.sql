-- One active cart per person per storefront. The wholesale site sells TechShop's own stock to
-- businesses; sharing one cart with the marketplace would put vendor items into business orders
-- (docs/plan.md 2026-12-10). 'market' covers the market website and the customer app.

-- +goose Up
alter table sales.carts add column channel text not null default 'market' check (channel in ('market', 'wholesale'));
drop index sales.carts_one_active_per_user;
create unique index carts_one_active_per_user on sales.carts (user_id, channel) where status = 'active' and user_id is not null and business_id is null;

-- +goose Down
drop index sales.carts_one_active_per_user;
update sales.carts set status = 'abandoned' where channel = 'wholesale' and status = 'active';
create unique index carts_one_active_per_user on sales.carts (user_id) where status = 'active' and user_id is not null and business_id is null;
alter table sales.carts drop column channel;
