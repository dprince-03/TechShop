-- Point of sale: stores, tills, shifts and till sales (M7 slice 1).

-- name: PosStores :many
select id, code, name, city, state_code from inventory.warehouses where kind = 'store' and is_active order by name;

-- name: PosStore :one
select id, code, name, address, city, state_code from inventory.warehouses where id = $1 and kind = 'store';

-- name: PosCreateTerminal :one
insert into pos.pos_terminals (warehouse_id, label) values ($1, $2) returning *;

-- name: PosSetTerminalStatus :one
update pos.pos_terminals set status = $2 where id = $1 returning *;

-- name: PosTerminals :many
-- Every till with its store and, when a shift is open, who is on it.
select t.id, t.label, t.status, t.warehouse_id, w.code as store_code, w.name as store_name,
       s.id as shift_id, s.cashier_id, s.opened_at,
       coalesce((select coalesce(nullif(trim(coalesce(u.first_name, '') || ' ' || coalesce(u.last_name, '')), ''), 'Staff')
          from identity.users u where u.id = s.cashier_id), '')::text as cashier_name
from pos.pos_terminals t
join inventory.warehouses w on w.id = t.warehouse_id
left join pos.pos_shifts s on s.terminal_id = t.id and s.closed_at is null
where (sqlc.narg('warehouse_id')::uuid is null or t.warehouse_id = sqlc.narg('warehouse_id'))
order by w.name, t.label;

-- name: PosTerminal :one
select t.*, w.code as store_code, w.name as store_name from pos.pos_terminals t
join inventory.warehouses w on w.id = t.warehouse_id where t.id = $1;

-- name: PosOpenShift :one
insert into pos.pos_shifts (terminal_id, cashier_id, opening_float_kobo) values ($1, $2, $3) returning *;

-- name: PosShiftForUpdate :one
select * from pos.pos_shifts where id = $1 for update;

-- name: PosShift :one
select s.*, t.label as terminal_label, t.warehouse_id, w.code as store_code, w.name as store_name,
       (select coalesce(nullif(trim(coalesce(u.first_name, '') || ' ' || coalesce(u.last_name, '')), ''), 'Staff')
          from identity.users u where u.id = s.cashier_id)::text as cashier_name,
       coalesce((select coalesce(nullif(trim(coalesce(u.first_name, '') || ' ' || coalesce(u.last_name, '')), ''), 'Staff')
          from identity.users u where u.id = s.closed_by), '')::text as closed_by_name
from pos.pos_shifts s
join pos.pos_terminals t on t.id = s.terminal_id
join inventory.warehouses w on w.id = t.warehouse_id
where s.id = $1;

-- name: PosMyOpenShift :one
-- The cashier's open shift (at most one per person: pos_shifts_one_open_per_cashier).
select id from pos.pos_shifts where cashier_id = $1 and closed_at is null order by opened_at desc limit 1;

-- name: PosCloseShift :one
update pos.pos_shifts
set closed_at = now(), closed_by = $2, expected_cash_kobo = $3, counted_cash_kobo = $4, close_note = sqlc.narg('note')
where id = $1 and closed_at is null
returning *;

-- name: PosShifts :many
-- Recent shifts, newest first, with their sales figures.
select s.id, s.opened_at, s.closed_at, s.opening_float_kobo, s.expected_cash_kobo, s.counted_cash_kobo, s.variance_kobo,
       t.label as terminal_label, w.name as store_name,
       (select coalesce(nullif(trim(coalesce(u.first_name, '') || ' ' || coalesce(u.last_name, '')), ''), 'Staff')
          from identity.users u where u.id = s.cashier_id)::text as cashier_name,
       (select count(*) from pos.pos_sales ps where ps.shift_id = s.id)::int as sales,
       (select coalesce(sum(o.total_kobo), 0) from pos.pos_sales ps join sales.orders o on o.id = ps.order_id
          where ps.shift_id = s.id)::bigint as total_kobo
from pos.pos_shifts s
join pos.pos_terminals t on t.id = s.terminal_id
join inventory.warehouses w on w.id = t.warehouse_id
where (sqlc.narg('open')::boolean is null or (s.closed_at is null) = sqlc.narg('open'))
order by s.opened_at desc
limit $1;

-- name: PosShiftTotals :one
-- What a shift took, by tender. Expected cash = opening float + cash sales.
select count(*)::int as sales,
       coalesce(sum(o.total_kobo) filter (where ps.tender = 'cash'), 0)::bigint as cash_kobo,
       coalesce(sum(o.total_kobo) filter (where ps.tender = 'card_terminal'), 0)::bigint as card_kobo
from pos.pos_sales ps join sales.orders o on o.id = ps.order_id
where ps.shift_id = $1;

-- name: PosShiftSales :many
select o.order_number, o.total_kobo, o.placed_at, ps.tender, ps.terminal_reference,
       (select count(*) from sales.order_lines ol where ol.order_id = o.id)::int as lines
from pos.pos_sales ps join sales.orders o on o.id = ps.order_id
where ps.shift_id = $1
order by o.placed_at desc;

-- name: PosCreateSale :exec
insert into pos.pos_sales (order_id, shift_id, tender, tendered_kobo, change_kobo, terminal_reference, customer_phone, sold_by)
values ($1, $2, $3, $4, $5, $6, $7, $8);

-- name: PosSaleByNumber :one
select o.id as order_id, o.order_number, o.total_kobo, o.vat_kobo, o.placed_at, ps.tender, ps.tendered_kobo, ps.change_kobo,
       ps.terminal_reference, ps.customer_phone, ps.shift_id, t.label as terminal_label,
       w.name as store_name, w.address as store_address, w.city as store_city,
       (select coalesce(nullif(trim(coalesce(u.first_name, '') || ' ' || coalesce(u.last_name, '')), ''), 'Staff')
          from identity.users u where u.id = ps.sold_by)::text as sold_by_name
from sales.orders o
join pos.pos_sales ps on ps.order_id = o.id
join pos.pos_shifts s on s.id = ps.shift_id
join pos.pos_terminals t on t.id = s.terminal_id
join inventory.warehouses w on w.id = t.warehouse_id
where o.order_number = $1;

-- name: PosSaleLines :many
select ol.product_name, ol.variant_name, ol.sku, ol.condition, ol.quantity, ol.unit_price_kobo, ol.line_total_kobo, ol.vat_kobo,
       ol.warranty_provider, ol.warranty_months, du.imei, du.serial_number
from sales.order_lines ol
left join inventory.device_units du on du.id = ol.device_unit_id
where ol.order_id = $1
order by ol.product_name, ol.sku, du.imei nulls first;

-- name: PosUnitInStore :one
-- A serialised unit scanned at the till: it must be TechShop's, in stock, in this store.
select du.id, du.variant_id, du.condition, du.imei, du.serial_number, du.status, du.warehouse_id,
       (du.owner_seller_id = (select id from sellers.sellers where type = 'first_party' order by created_at limit 1)) as first_party
from inventory.device_units du
where (du.imei = @code::text or du.serial_number = @code::text)
order by (du.warehouse_id = @warehouse_id::uuid) desc, (du.status = 'in_stock') desc
limit 1;

-- name: PosVariantBySKU :one
select id from catalog.product_variants where upper(sku) = upper(@sku::text) or gtin = @sku::text limit 1;

-- name: PosItem :many
-- What the till can sell for a variant: TechShop's active listing per condition, with the
-- store's free stock of it.
select l.id as listing_id, l.price_kobo, l.condition, l.seller_id, v.id as variant_id, v.sku, v.name as variant_name, v.is_serialised,
       p.name as product_name, l.warranty_provider, l.warranty_months,
       coalesce((select il.on_hand - il.reserved from inventory.inventory_levels il
                 where il.warehouse_id = @warehouse_id::uuid and il.variant_id = v.id and il.condition = l.condition
                   and il.owner_seller_id = l.seller_id), 0)::int as in_store
from catalog.listings l
join sellers.sellers s on s.id = l.seller_id and s.type = 'first_party' and s.status = 'active'
join catalog.product_variants v on v.id = l.variant_id
join catalog.products p on p.id = v.product_id
where l.variant_id = @variant_id::uuid and l.status = 'active'
order by l.condition;

-- name: PosSetUnitSold :execrows
update inventory.device_units set status = 'sold', updated_at = now()
where id = $1 and status = 'in_stock' and warehouse_id = $2;
