-- Purchasing (M6 slice 6): suppliers, purchase orders with finance approval above the
-- threshold, and goods receipts that put stock in. Plan: docs/plan.md 2026-12-07.

-- +goose Up
alter table purchasing.purchase_orders
  add column notes          text,
  add column submitted_at   timestamptz,
  add column approved_at    timestamptz,
  add column sent_at        timestamptz,
  add column cancelled_at   timestamptz,
  add column cancel_reason  text,
  add constraint purchase_orders_approval_check check ((approved_by is null) = (approved_at is null)),
  add constraint purchase_orders_cancel_check check ((status = 'cancelled') = (cancelled_at is not null));

alter table purchasing.purchase_order_lines
  add constraint purchase_order_lines_unique unique (purchase_order_id, variant_id, condition);

create unique index suppliers_rc_number_key on purchasing.suppliers (upper(rc_number)) where rc_number is not null;
create unique index suppliers_name_key on purchasing.suppliers (lower(name));

create table purchasing.goods_receipt_lines (
  id                       uuid primary key default gen_random_uuid(),
  goods_receipt_id         uuid not null references purchasing.goods_receipts (id) on delete cascade,
  purchase_order_line_id   uuid not null references purchasing.purchase_order_lines (id),
  quantity                 integer not null check (quantity > 0),
  unique (goods_receipt_id, purchase_order_line_id)
);
comment on table purchasing.goods_receipt_lines is '[purchasing] What one delivery brought in, per PO line (serialised units are in inventory.stock_movements with the receipt as reference).';
create index goods_receipt_lines_purchase_order_line_id_idx on purchasing.goods_receipt_lines (purchase_order_line_id);

-- +goose Down
drop table if exists purchasing.goods_receipt_lines;
drop index if exists purchasing.suppliers_name_key;
drop index if exists purchasing.suppliers_rc_number_key;
alter table purchasing.purchase_order_lines drop constraint if exists purchase_order_lines_unique;
alter table purchasing.purchase_orders
  drop constraint if exists purchase_orders_cancel_check,
  drop constraint if exists purchase_orders_approval_check,
  drop column if exists cancel_reason,
  drop column if exists cancelled_at,
  drop column if exists sent_at,
  drop column if exists approved_at,
  drop column if exists submitted_at,
  drop column if exists notes;
