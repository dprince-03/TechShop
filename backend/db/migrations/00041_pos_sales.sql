-- Point of sale (M7 slice 1): till sales and shift close. A till sale is an order with
-- channel 'pos' (paid and collected at the counter); this table keeps what only the till knows:
-- the tender, cash handed over and change, the card slip, and who sold it.
-- Plan: docs/plan.md 2026-12-07 "M7 started".

-- +goose Up
create table pos.pos_sales (
  order_id            uuid primary key references sales.orders (id),
  shift_id            uuid not null references pos.pos_shifts (id),
  tender              text not null check (tender in ('cash', 'card_terminal')),
  tendered_kobo       bigint check (tendered_kobo > 0),
  change_kobo         bigint check (change_kobo >= 0),
  terminal_reference  text check (terminal_reference ~ '^[A-Za-z0-9-]{6,40}$'),
  customer_phone      text check (customer_phone ~ '^\+234[0-9]{10}$'),
  sold_by             uuid not null references identity.staff_members (user_id),
  created_at          timestamptz not null default now(),
  -- Cash needs the amount handed over; a card sale needs the slip reference (and has no change).
  check (tender <> 'cash' or (tendered_kobo is not null and change_kobo is not null and terminal_reference is null)),
  check (tender <> 'card_terminal' or (terminal_reference is not null and tendered_kobo is null and change_kobo is null))
);
comment on table pos.pos_sales is '[pos] Till details of a POS order: tender, cash and change, card slip reference, seller.';
create index pos_sales_shift_id_idx on pos.pos_sales (shift_id);
create index pos_sales_sold_by_idx on pos.pos_sales (sold_by);
-- One card slip pays one sale: a reused slip is the classic till fraud.
create unique index pos_sales_terminal_reference_key on pos.pos_sales (upper(terminal_reference)) where terminal_reference is not null;

-- Closing a shift: someone other than the cashier counts and closes it (separation of duties).
alter table pos.pos_shifts
  add column closed_by   uuid references identity.staff_members (user_id),
  add column close_note  text,
  add constraint pos_shifts_closed_by_check check ((closed_at is null) = (closed_by is null)),
  add constraint pos_shifts_closer_not_cashier check (closed_by is null or closed_by <> cashier_id);
create index pos_shifts_closed_by_idx on pos.pos_shifts (closed_by);
create index pos_shifts_terminal_opened_idx on pos.pos_shifts (terminal_id, opened_at desc);
-- A cashier works one till at a time.
create unique index pos_shifts_one_open_per_cashier on pos.pos_shifts (cashier_id) where closed_at is null;

-- +goose Down
drop index if exists pos.pos_shifts_one_open_per_cashier;
drop index if exists pos.pos_shifts_terminal_opened_idx;
drop index if exists pos.pos_shifts_closed_by_idx;
alter table pos.pos_shifts
  drop constraint if exists pos_shifts_closer_not_cashier,
  drop constraint if exists pos_shifts_closed_by_check,
  drop column if exists close_note,
  drop column if exists closed_by;
drop table if exists pos.pos_sales;
