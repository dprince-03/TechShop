-- B2B receipts (M6 slice 5b): payments finance records by hand (a cleared cheque or a direct
-- bank transfer) and credit notes (a refund on a pay-on-account order reduces what the business
-- owes instead of sending money back). Plan: docs/plan.md 2026-12-07.

-- +goose Up
alter table b2b.receipts
  drop constraint receipts_source_check,
  add constraint receipts_source_check check (source in ('payment', 'reserved_account', 'manual', 'credit_note')),
  add column refund_id    uuid unique references payments.refunds (id),
  add column recorded_by  uuid references identity.users (id),
  add column note         text,
  add constraint receipts_credit_note_check check ((source = 'credit_note') = (refund_id is not null)),
  add constraint receipts_manual_check check ((source = 'manual') = (recorded_by is not null));
comment on column b2b.receipts.recorded_by is 'Finance staff who recorded a manual (cheque or direct transfer) payment.';
comment on column b2b.receipts.refund_id is 'The refund a credit note comes from.';
create index receipts_recorded_by_idx on b2b.receipts (recorded_by);

-- +goose Down
drop index if exists b2b.receipts_recorded_by_idx;
delete from b2b.invoice_allocations a using b2b.receipts r where a.receipt_id = r.id and r.source in ('manual', 'credit_note');
delete from b2b.receipts where source in ('manual', 'credit_note');
alter table b2b.receipts
  drop constraint if exists receipts_manual_check,
  drop constraint if exists receipts_credit_note_check,
  drop column if exists note,
  drop column if exists recorded_by,
  drop column if exists refund_id,
  drop constraint receipts_source_check,
  add constraint receipts_source_check check (source in ('payment', 'reserved_account'));
