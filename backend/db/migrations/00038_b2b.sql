-- B2B (M6): business verification and members, credit proposals with dual control, quotes sent
-- and accepted, orders waiting for a business approver, invoices with a buyer snapshot, and
-- receipts (card, one-time transfer or reserved-account deposits) allocated to invoices.
-- Plan: docs/payments-finance.md §10, identity-access.md §7.3, docs/plan.md 2026-12-07.

-- +goose Up
alter table b2b.businesses
  drop constraint businesses_status_check,
  add constraint businesses_status_check check (status in ('pending_verification', 'active', 'suspended', 'rejected')),
  add column email          citext,
  add column phone          text check (phone ~ '^\+234[0-9]{10}$'),
  add column state_code     text references identity.nigerian_states (code),
  add column city           text,
  add column address_line   text,
  add column created_by     uuid references identity.users (id),
  add column verified_by    uuid references identity.users (id),
  add column verified_at    timestamptz,
  add column status_reason  text,
  add constraint businesses_verified_check check (status <> 'active' or (verified_by is not null and verified_at is not null));
comment on column b2b.businesses.status_reason is 'Shown to the business when verification is refused or the account is suspended.';
create index businesses_status_idx on b2b.businesses (status, created_at);
create index businesses_created_by_idx on b2b.businesses (created_by);
create index businesses_verified_by_idx on b2b.businesses (verified_by);

create table b2b.business_invites (
  id                   uuid primary key default gen_random_uuid(),
  business_id          uuid not null references b2b.businesses (id) on delete cascade,
  phone                text,
  email                text,
  role                 text not null check (role in ('admin', 'buyer', 'approver')),
  approval_limit_kobo  bigint check (approval_limit_kobo >= 0),
  token_hash           bytea not null unique,
  invited_by           uuid not null references identity.users (id),
  expires_at           timestamptz not null,
  accepted_by          uuid references identity.users (id),
  accepted_at          timestamptz,
  revoked_at           timestamptz,
  created_at           timestamptz not null default now(),
  check ((phone is null) <> (email is null)),
  check ((accepted_by is null) = (accepted_at is null))
);
comment on table b2b.business_invites is '[b2b] Invitations to join a business account (single-use link, 7 days, token hashed).';
create index business_invites_business_idx on b2b.business_invites (business_id, created_at desc);
create index business_invites_invited_by_idx on b2b.business_invites (invited_by);
create index business_invites_accepted_by_idx on b2b.business_invites (accepted_by);
create unique index business_invites_one_open on b2b.business_invites (business_id, coalesce(phone, email))
  where accepted_at is null and revoked_at is null;

-- Credit: the business applies, an account manager proposes, finance approves (approver ≠ proposer).
alter table b2b.credit_accounts
  drop constraint credit_accounts_status_check,
  add constraint credit_accounts_status_check check (status in ('applied', 'proposed', 'approved', 'declined', 'on_hold', 'suspended', 'closed')),
  add column requested_limit_kobo  bigint check (requested_limit_kobo > 0),
  add column application_note      text,
  add column applied_by            uuid references identity.users (id),
  add column proposed_limit_kobo   bigint check (proposed_limit_kobo > 0),
  add column proposed_term_days    integer check (proposed_term_days between 1 and 180),
  add column proposed_by           uuid references identity.users (id),
  add column proposed_at           timestamptz,
  add column decision_note         text,
  add column hold_reason           text,
  add column auto_hold             boolean not null default false,
  add constraint credit_accounts_sod_check check (approved_by is null or proposed_by is null or approved_by <> proposed_by);
comment on column b2b.credit_accounts.auto_hold is 'True when the hold was placed by the dunning job (lifts itself once nothing is 30+ days overdue).';
create index credit_accounts_status_idx on b2b.credit_accounts (status);
create index credit_accounts_proposed_by_idx on b2b.credit_accounts (proposed_by);
create index credit_accounts_applied_by_idx on b2b.credit_accounts (applied_by);

alter table b2b.quotes
  add column sent_by         uuid references identity.users (id),
  add column sent_at         timestamptz,
  add column decided_at      timestamptz,
  add column decline_reason  text,
  add column staff_note      text,
  add column delivery_fee_kobo bigint check (delivery_fee_kobo >= 0);
comment on column b2b.quotes.staff_note is 'Shown to the buyer with the priced quote.';
create index quotes_status_idx on b2b.quotes (status, created_at);
create index quotes_sent_by_idx on b2b.quotes (sent_by);

-- An order above a buyer's approval limit waits here (stock held) for an approver or admin.
create table b2b.order_approvals (
  order_id      uuid primary key references sales.orders (id) on delete cascade,
  business_id   uuid not null references b2b.businesses (id),
  requested_by  uuid not null references identity.users (id),
  provider      text not null,
  limit_kobo    bigint not null check (limit_kobo >= 0),
  status        text not null default 'pending' check (status in ('pending', 'approved', 'rejected', 'expired')),
  decided_by    uuid references identity.users (id),
  decided_at    timestamptz,
  reason        text,
  created_at    timestamptz not null default now(),
  check (decided_by is distinct from requested_by),
  check ((status = 'pending') = (decided_at is null))
);
comment on table b2b.order_approvals is '[b2b] Orders above the buyer''s approval limit, waiting for an approver (24-hour proforma window).';
create index order_approvals_pending_idx on b2b.order_approvals (business_id, created_at) where status = 'pending';
create index order_approvals_requested_by_idx on b2b.order_approvals (requested_by);
create index order_approvals_decided_by_idx on b2b.order_approvals (decided_by);

-- Invoices keep the buyer's details as issued, and later the NRS invoice reference number.
alter table finance.invoices
  add column bill_to  jsonb not null default '{}',
  add column irn      text unique;
comment on column finance.invoices.irn is 'Invoice reference number from NRS e-invoicing (MBS), once submission is in place.';
create index invoices_business_issued_idx on finance.invoices (business_id, issued_at desc);

-- Money received from a business, then allocated to its invoices (oldest first unless named).
create table b2b.receipts (
  id                  uuid primary key default gen_random_uuid(),
  business_id         uuid not null references b2b.businesses (id),
  source              text not null check (source in ('payment', 'reserved_account')),
  payment_id          uuid unique references payments.payments (id),
  provider            text not null,
  provider_reference  text not null,
  amount_kobo         bigint not null check (amount_kobo > 0),
  unapplied_kobo      bigint not null check (unapplied_kobo >= 0),
  narration           text,
  received_at         timestamptz not null default now(),
  check (unapplied_kobo <= amount_kobo),
  check ((source = 'payment') = (payment_id is not null)),
  unique (provider, provider_reference)
);
comment on table b2b.receipts is '[b2b] Payments received from a business; unapplied_kobo is held on account for the next invoice.';
create index receipts_business_idx on b2b.receipts (business_id, received_at desc);
create index receipts_unapplied_idx on b2b.receipts (business_id, received_at) where unapplied_kobo > 0;

create table b2b.invoice_allocations (
  receipt_id   uuid not null references b2b.receipts (id),
  invoice_id   uuid not null references finance.invoices (id),
  amount_kobo  bigint not null check (amount_kobo > 0),
  created_at   timestamptz not null default now(),
  primary key (receipt_id, invoice_id)
);
comment on table b2b.invoice_allocations is '[b2b] How much of a receipt paid which invoice.';
create index invoice_allocations_invoice_id_idx on b2b.invoice_allocations (invoice_id);

alter table payments.virtual_accounts add column account_reference text unique;

-- Money received from a business against its invoices (Dr provider clearing, Cr receivable).
alter table finance.ledger_journals drop constraint ledger_journals_kind_check;
alter table finance.ledger_journals add constraint ledger_journals_kind_check check (kind in ('sale', 'delivery_fee', 'commission', 'payout',
  'refund', 'chargeback', 'adjustment', 'reversal', 'settlement', 'fee', 'cogs', 'store_credit', 'write_off', 'trade_in', 'receipt'));

-- +goose Down
alter table finance.ledger_journals drop constraint ledger_journals_kind_check;
alter table finance.ledger_journals add constraint ledger_journals_kind_check check (kind in ('sale', 'delivery_fee', 'commission', 'payout',
  'refund', 'chargeback', 'adjustment', 'reversal', 'settlement', 'fee', 'cogs', 'store_credit', 'write_off', 'trade_in'));
alter table payments.virtual_accounts drop column if exists account_reference;
drop table if exists b2b.invoice_allocations, b2b.receipts, b2b.order_approvals, b2b.business_invites;
alter table finance.invoices drop column if exists irn, drop column if exists bill_to;
drop index if exists finance.invoices_business_issued_idx;
drop index if exists b2b.quotes_status_idx, b2b.quotes_sent_by_idx;
alter table b2b.quotes drop column if exists sent_by, drop column if exists sent_at, drop column if exists decided_at,
  drop column if exists decline_reason, drop column if exists staff_note, drop column if exists delivery_fee_kobo;
drop index if exists b2b.credit_accounts_status_idx, b2b.credit_accounts_proposed_by_idx, b2b.credit_accounts_applied_by_idx;
alter table b2b.credit_accounts
  drop constraint if exists credit_accounts_sod_check,
  drop column if exists requested_limit_kobo, drop column if exists application_note, drop column if exists applied_by,
  drop column if exists proposed_limit_kobo, drop column if exists proposed_term_days, drop column if exists proposed_by,
  drop column if exists proposed_at, drop column if exists decision_note, drop column if exists hold_reason, drop column if exists auto_hold,
  drop constraint credit_accounts_status_check,
  add constraint credit_accounts_status_check check (status in ('applied', 'approved', 'on_hold', 'suspended', 'closed'));
drop index if exists b2b.businesses_status_idx, b2b.businesses_created_by_idx, b2b.businesses_verified_by_idx;
alter table b2b.businesses
  drop constraint if exists businesses_verified_check,
  drop column if exists email, drop column if exists phone, drop column if exists state_code, drop column if exists city,
  drop column if exists address_line, drop column if exists created_by, drop column if exists verified_by,
  drop column if exists verified_at, drop column if exists status_reason,
  drop constraint businesses_status_check,
  add constraint businesses_status_check check (status in ('pending_verification', 'active', 'suspended'));
