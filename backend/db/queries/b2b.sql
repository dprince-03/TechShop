-- ---- Businesses

-- name: B2BCreateBusiness :one
insert into b2b.businesses (legal_name, rc_number, tin, type, size_band, email, phone, state_code, city, address_line, created_by)
values ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11) returning *;

-- name: B2BGetBusiness :one
select * from b2b.businesses where id = $1;

-- name: B2BGetBusinessForUpdate :one
select * from b2b.businesses where id = $1 for update;

-- name: B2BCountCreatedBy :one
select count(*) from b2b.businesses where created_by = $1 and status in ('pending_verification', 'active');

-- name: B2BRCTaken :one
select exists (select 1 from b2b.businesses where rc_number = $1)::boolean;

-- name: B2BBusinessesForUser :many
select b.*, m.role as member_role, m.approval_limit_kobo as member_limit_kobo
from b2b.business_members m join b2b.businesses b on b.id = m.business_id
where m.user_id = $1 order by m.created_at;

-- name: B2BMember :one
select * from b2b.business_members where business_id = $1 and user_id = $2;

-- name: B2BAddMember :exec
insert into b2b.business_members (business_id, user_id, role, approval_limit_kobo) values ($1, $2, $3, $4);

-- name: B2BSetMember :execrows
update b2b.business_members set role = $3, approval_limit_kobo = $4 where business_id = $1 and user_id = $2;

-- name: B2BRemoveMember :execrows
delete from b2b.business_members where business_id = $1 and user_id = $2;

-- name: B2BCountAdmins :one
select count(*) from b2b.business_members where business_id = $1 and role = 'admin';

-- name: B2BMembers :many
select m.user_id, m.role, m.approval_limit_kobo, m.created_at, u.first_name, u.last_name, u.phone, u.email
from b2b.business_members m join identity.users u on u.id = m.user_id
where m.business_id = $1 order by m.created_at;

-- name: B2BAdmins :many
select m.user_id from b2b.business_members m where m.business_id = $1 and m.role = 'admin';

-- name: B2BIsTradeBuyer :one
-- Trade (tier) prices are for members of an active business.
select exists (select 1 from b2b.business_members m join b2b.businesses b on b.id = m.business_id
               where m.user_id = $1 and b.status = 'active')::boolean;

-- name: B2BUpdateBusiness :one
update b2b.businesses set tin = $2, size_band = $3, email = $4, phone = $5, state_code = $6, city = $7, address_line = $8
where id = $1 returning *;

-- name: B2BSetStatus :one
update b2b.businesses set status = $2, status_reason = $3,
  verified_by = case when $2 = 'active' and verified_by is null then sqlc.narg('actor')::uuid else verified_by end,
  verified_at = case when $2 = 'active' and verified_at is null then now() else verified_at end
where id = $1 returning *;

-- name: B2BSetAccountManager :one
update b2b.businesses set account_manager_id = $2 where id = $1 returning *;

-- name: B2BStaffList :many
select b.*,
  (select count(*) from b2b.business_members m where m.business_id = b.id)::int as member_count,
  ca.status as credit_status, ca.limit_kobo as credit_limit_kobo,
  am.first_name as manager_first_name, am.last_name as manager_last_name
from b2b.businesses b
left join b2b.credit_accounts ca on ca.business_id = b.id
left join identity.users am on am.id = b.account_manager_id
where (sqlc.narg('status')::text is null or b.status = sqlc.narg('status'))
  and (sqlc.narg('q')::text is null or b.legal_name ilike '%' || sqlc.narg('q') || '%' or b.rc_number = sqlc.narg('q') or b.email = sqlc.narg('q'))
order by (b.status = 'pending_verification') desc, b.created_at desc
limit 200;

-- name: B2BAccountManagers :many
-- Active staff who can price quotes (account managers).
select distinct u.id, u.first_name, u.last_name
from identity.users u
join identity.staff_members sm on sm.user_id = u.id and sm.status = 'active'
join identity.staff_roles sr on sr.user_id = u.id
join identity.role_permissions rp on rp.role_id = sr.role_id
join identity.permissions p on p.id = rp.permission_id
where p.key = 'business.quotes' and u.status = 'active'
order by u.first_name, u.last_name;

-- ---- Invites

-- name: B2BCreateInvite :one
insert into b2b.business_invites (business_id, phone, email, role, approval_limit_kobo, token_hash, invited_by, expires_at)
values ($1, $2, $3, $4, $5, $6, $7, $8) returning *;

-- name: B2BOpenInvites :many
select i.*, u.first_name as invited_by_first_name from b2b.business_invites i join identity.users u on u.id = i.invited_by
where i.business_id = $1 and i.accepted_at is null and i.revoked_at is null order by i.created_at desc;

-- name: B2BGetInvite :one
select * from b2b.business_invites where id = $1 and business_id = $2;

-- name: B2BInviteByToken :one
select i.*, b.legal_name, b.status as business_status from b2b.business_invites i join b2b.businesses b on b.id = i.business_id
where i.token_hash = $1;

-- name: B2BRenewInvite :one
update b2b.business_invites set token_hash = $2, expires_at = $3 where id = $1 and accepted_at is null and revoked_at is null returning *;

-- name: B2BRevokeInvite :execrows
update b2b.business_invites set revoked_at = now() where id = $1 and business_id = $2 and accepted_at is null and revoked_at is null;

-- name: B2BAcceptInvite :execrows
update b2b.business_invites set accepted_by = $2, accepted_at = now()
where id = $1 and accepted_at is null and revoked_at is null and expires_at > now();

-- name: B2BGetBusinessByRC :one
select * from b2b.businesses where rc_number = $1;

-- ---- Quotes

-- name: B2BCreateQuote :one
insert into b2b.quotes (business_id, requested_by, contact_name, contact_email, contact_phone, company_name, delivery_state, needed_by,
  needs_vat_invoice, wants_credit, notes)
values ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11) returning *;

-- name: B2BAddQuoteLine :one
insert into b2b.quote_lines (quote_id, listing_id, description, quantity, unit_price_kobo) values ($1, $2, $3, $4, $5) returning *;

-- name: B2BDeleteQuoteLines :exec
delete from b2b.quote_lines where quote_id = $1;

-- name: B2BQuoteByNumber :one
select * from b2b.quotes where quote_number = $1;

-- name: B2BQuoteForUpdate :one
select * from b2b.quotes where quote_number = $1 for update;

-- name: B2BQuoteLines :many
select ql.*, p.name as product_name, p.slug as product_slug, v.name as variant_name, v.sku, l.price_kobo as list_price_kobo,
       l.status as listing_status, s.type as seller_type,
       coalesce((select sum(il.on_hand - il.reserved) from inventory.inventory_levels il
                 where il.variant_id = l.variant_id and il.condition = l.condition and il.owner_seller_id = l.seller_id), 0)::int as available
from b2b.quote_lines ql
left join catalog.listings l on l.id = ql.listing_id
left join catalog.product_variants v on v.id = l.variant_id
left join catalog.products p on p.id = v.product_id
left join sellers.sellers s on s.id = l.seller_id
where ql.quote_id = $1 order by ql.id;

-- name: B2BClaimQuote :one
update b2b.quotes set assigned_to = $2, status = case when status = 'requested' then 'drafting' else status end
where id = $1 returning *;

-- name: B2BPriceQuote :one
update b2b.quotes set delivery_fee_kobo = $2, valid_until = $3, staff_note = $4, total_kobo = $5, status = 'drafting'
where id = $1 returning *;

-- name: B2BSendQuote :one
update b2b.quotes set status = 'sent', sent_by = $2, sent_at = now() where id = $1 and status = 'drafting' returning *;

-- name: B2BDecideQuote :one
update b2b.quotes set status = $2, decided_at = now(), decline_reason = $3 where id = $1 returning *;

-- name: B2BLinkQuote :one
update b2b.quotes set business_id = $2 where id = $1 and business_id is null returning *;

-- name: B2BQuotesForBusiness :many
select q.*, (select count(*) from b2b.quote_lines ql where ql.quote_id = q.id)::int as line_count,
       coalesce((select o.order_number from sales.orders o where o.quote_id = q.id and o.status <> 'cancelled' limit 1), '')::text as order_number
from b2b.quotes q where q.business_id = $1 order by q.created_at desc limit 100;

-- name: B2BStaffQuotes :many
select q.*, (select count(*) from b2b.quote_lines ql where ql.quote_id = q.id)::int as line_count,
       b.legal_name as business_name, a.first_name as assignee_first_name, a.last_name as assignee_last_name,
       coalesce((select o.order_number from sales.orders o where o.quote_id = q.id and o.status <> 'cancelled' limit 1), '')::text as order_number
from b2b.quotes q
left join b2b.businesses b on b.id = q.business_id
left join identity.users a on a.id = q.assigned_to
where (sqlc.narg('status')::text is null
       or (sqlc.narg('status') = 'open' and q.status in ('requested', 'drafting'))
       or q.status = sqlc.narg('status'))
  and (sqlc.narg('assignee')::uuid is null or q.assigned_to = sqlc.narg('assignee'))
  and (sqlc.narg('q')::text is null or q.quote_number = upper(sqlc.narg('q')) or b.legal_name ilike '%' || sqlc.narg('q') || '%'
       or q.company_name ilike '%' || sqlc.narg('q') || '%' or q.contact_email = sqlc.narg('q'))
order by (q.status = 'requested') desc, q.created_at desc
limit 200;

-- name: B2BExpireQuotes :many
update b2b.quotes set status = 'expired', decided_at = now()
where status = 'sent' and valid_until < (now() at time zone 'Africa/Lagos')::date
returning *;

-- ---- Credit and order approvals

-- name: B2BCreditForUpdate :one
select * from b2b.credit_accounts where business_id = $1 for update;

-- name: B2BCreditUsed :one
-- Credit in use: unpaid invoice balances plus on-account orders not yet invoiced, less money
-- received and not yet applied (can be negative: the caller floors it at zero).
select (coalesce((select sum(i.total_kobo - i.amount_paid_kobo) from finance.invoices i
                  where i.business_id = $1 and i.status in ('issued', 'partially_paid', 'overdue')), 0)
      + coalesce((select sum(o.total_kobo) from sales.orders o
                  join payments.payments p on p.order_id = o.id and p.provider = 'credit' and p.status = 'succeeded'
                  where o.business_id = $1 and o.status not in ('cancelled', 'refunded')
                    and not exists (select 1 from finance.invoices i where i.order_id = o.id)), 0)
      - coalesce((select sum(r.unapplied_kobo) from b2b.receipts r where r.business_id = $1), 0))::bigint as used_kobo;

-- name: B2BCreateApproval :exec
insert into b2b.order_approvals (order_id, business_id, requested_by, provider, limit_kobo) values ($1, $2, $3, $4, $5);

-- name: B2BApprovalForUpdate :one
select a.*, o.order_number, o.total_kobo, o.status as order_status, o.payment_due_at
from b2b.order_approvals a join sales.orders o on o.id = a.order_id
where a.order_id = $1 and a.business_id = $2 for update of a;

-- name: B2BDecideApproval :exec
update b2b.order_approvals set status = $2, decided_by = $3, decided_at = now(), reason = $4 where order_id = $1 and status = 'pending';

-- name: B2BApprovals :many
select a.*, o.order_number, o.total_kobo, o.payment_due_at, u.first_name, u.last_name
from b2b.order_approvals a
join sales.orders o on o.id = a.order_id
join identity.users u on u.id = a.requested_by
where a.business_id = $1 and (sqlc.narg('status')::text is null or a.status = sqlc.narg('status'))
order by a.created_at desc limit 100;

-- name: B2BExpireApprovals :many
update b2b.order_approvals a set status = 'expired', decided_at = now()
from sales.orders o
where o.id = a.order_id and a.status = 'pending' and (o.status <> 'pending_payment' or o.payment_due_at < now())
returning a.order_id, a.business_id, a.requested_by;

-- name: B2BReopenQuotes :many
-- An accepted quote whose order lapsed unpaid (or was turned down by an approver) can be
-- accepted again while its prices still hold.
update b2b.quotes q set status = 'sent', decided_at = null
where q.status = 'accepted' and q.valid_until >= (now() at time zone 'Africa/Lagos')::date
  and not exists (select 1 from sales.orders o where o.quote_id = q.id and o.status <> 'cancelled')
returning q.id;

-- name: B2BCredit :one
select * from b2b.credit_accounts where business_id = $1;

-- name: B2BApplyCredit :one
-- A new application, or a fresh one after a decline or closure (limit and term reset).
insert into b2b.credit_accounts (business_id, status, requested_limit_kobo, term_days, application_note, applied_by)
values ($1, 'applied', $2, $3, $4, $5)
on conflict (business_id) do update set status = 'applied', requested_limit_kobo = excluded.requested_limit_kobo, term_days = excluded.term_days,
  application_note = excluded.application_note, applied_by = excluded.applied_by, limit_kobo = 0, approved_by = null, approved_at = null,
  proposed_limit_kobo = null, proposed_term_days = null, proposed_by = null, proposed_at = null, decision_note = null, hold_reason = null,
  auto_hold = false, updated_at = now()
where b2b.credit_accounts.status in ('declined', 'closed')
returning *;

-- name: B2BProposeCredit :one
-- New accounts move to 'proposed'; a live account keeps its terms until the change is approved.
update b2b.credit_accounts set proposed_limit_kobo = $2, proposed_term_days = $3, proposed_by = $4, proposed_at = now(), decision_note = $5,
  status = case when status = 'applied' then 'proposed' else status end, updated_at = now()
where business_id = $1 returning *;

-- name: B2BApproveCredit :one
update b2b.credit_accounts set limit_kobo = proposed_limit_kobo, term_days = proposed_term_days, approved_by = $2, approved_at = now(),
  status = case when status in ('applied', 'proposed') then 'approved' else status end, decision_note = $3,
  proposed_limit_kobo = null, proposed_term_days = null, proposed_at = null, updated_at = now()
where business_id = $1 and proposed_limit_kobo is not null returning *;

-- name: B2BDeclineCredit :one
-- Declining a first application closes it; declining a change keeps the current terms.
update b2b.credit_accounts set status = case when status in ('applied', 'proposed') then 'declined' else status end, decision_note = $2,
  proposed_limit_kobo = null, proposed_term_days = null, proposed_by = null, proposed_at = null, updated_at = now()
where business_id = $1 returning *;

-- name: B2BSetCreditStatus :one
update b2b.credit_accounts set status = $2, hold_reason = $3, auto_hold = $4, updated_at = now() where business_id = $1 returning *;

-- name: B2BStaffCredit :many
select ca.*, b.legal_name, coalesce(ca.proposed_limit_kobo, ca.requested_limit_kobo) as asked_kobo
from b2b.credit_accounts ca join b2b.businesses b on b.id = ca.business_id
where (sqlc.narg('status')::text is null
       or (sqlc.narg('status') = 'waiting' and (ca.status in ('applied', 'proposed') or ca.proposed_limit_kobo is not null))
       or ca.status = sqlc.narg('status'))
order by ca.updated_at desc limit 200;

-- ---- Invoices

-- name: B2BCreateInvoice :one
insert into finance.invoices (business_id, order_id, kind, due_at, subtotal_kobo, vat_kobo, total_kobo, amount_paid_kobo, status, bill_to)
values ($1, $2, 'tax', $3, $4, $5, $6, $7, $8, $9)
on conflict (order_id) do nothing
returning *;

-- name: B2BInvoiceForOrder :one
select * from finance.invoices where order_id = $1;

-- name: B2BInvoices :many
select i.*, o.order_number from finance.invoices i join sales.orders o on o.id = i.order_id
where i.business_id = $1 and (sqlc.narg('status')::text is null
  or (sqlc.narg('status') = 'open' and i.status in ('issued', 'partially_paid', 'overdue')) or i.status = sqlc.narg('status'))
order by i.issued_at desc limit 200;

-- name: B2BInvoiceByNumber :one
select i.*, o.order_number from finance.invoices i join sales.orders o on o.id = i.order_id where i.invoice_number = $1;

-- name: B2BStaffInvoices :many
select i.*, o.order_number, b.legal_name from finance.invoices i
join sales.orders o on o.id = i.order_id
join b2b.businesses b on b.id = i.business_id
where (sqlc.narg('status')::text is null
       or (sqlc.narg('status') = 'open' and i.status in ('issued', 'partially_paid', 'overdue')) or i.status = sqlc.narg('status'))
  and (sqlc.narg('business')::uuid is null or i.business_id = sqlc.narg('business'))
order by (i.status = 'overdue') desc, i.due_at limit 300;

-- name: B2BReceivablesAgeing :many
-- Open balances by business in ageing buckets (days past due).
select b.id as business_id, b.legal_name,
  coalesce(sum(i.total_kobo - i.amount_paid_kobo) filter (where i.due_at >= now()), 0)::bigint as current_kobo,
  coalesce(sum(i.total_kobo - i.amount_paid_kobo) filter (where i.due_at < now() and i.due_at >= now() - interval '30 days'), 0)::bigint as days_1_30_kobo,
  coalesce(sum(i.total_kobo - i.amount_paid_kobo) filter (where i.due_at < now() - interval '30 days' and i.due_at >= now() - interval '60 days'), 0)::bigint as days_31_60_kobo,
  coalesce(sum(i.total_kobo - i.amount_paid_kobo) filter (where i.due_at < now() - interval '60 days'), 0)::bigint as days_over_60_kobo
from finance.invoices i join b2b.businesses b on b.id = i.business_id
where i.status in ('issued', 'partially_paid', 'overdue')
group by b.id, b.legal_name
order by sum(i.total_kobo - i.amount_paid_kobo) desc;

-- name: B2BVoidInvoice :one
update finance.invoices set status = 'void', updated_at = now() where id = $1 and amount_paid_kobo = 0 and status in ('issued', 'overdue') returning *;

-- name: B2BMarkOverdue :many
update finance.invoices set status = 'overdue', updated_at = now()
where status in ('issued', 'partially_paid') and due_at < now() returning id;

-- name: B2BInvoicesDueOn :many
-- Open invoices whose due date (Lagos) is the given day: for reminders.
select i.*, b.legal_name, b.email from finance.invoices i join b2b.businesses b on b.id = i.business_id
where i.status in ('issued', 'partially_paid', 'overdue') and (i.due_at at time zone 'Africa/Lagos')::date = @day::date;

-- name: B2BAutoHold :many
-- Approved lines of businesses with an invoice 30+ days overdue go on hold.
update b2b.credit_accounts ca set status = 'on_hold', auto_hold = true, hold_reason = 'An invoice is more than 30 days overdue', updated_at = now()
where ca.status = 'approved' and exists (select 1 from finance.invoices i where i.business_id = ca.business_id
  and i.status in ('issued', 'partially_paid', 'overdue') and i.due_at < now() - interval '30 days')
returning ca.business_id;

-- name: B2BAutoRelease :many
-- Holds placed by the job lift once nothing is 30+ days overdue.
update b2b.credit_accounts ca set status = 'approved', auto_hold = false, hold_reason = null, updated_at = now()
where ca.status = 'on_hold' and ca.auto_hold and not exists (select 1 from finance.invoices i where i.business_id = ca.business_id
  and i.status in ('issued', 'partially_paid', 'overdue') and i.due_at < now() - interval '30 days')
returning ca.business_id;

-- name: B2BDevBackdateInvoice :exec
-- Development and tests only: move an invoice's dates back to exercise dunning.
update finance.invoices set issued_at = issued_at - make_interval(days => @days::int), due_at = due_at - make_interval(days => @days::int) where id = $1;

-- ---- Receipts

-- name: B2BInvoiceGet :one
select * from finance.invoices where id = $1;

-- name: B2BCreateReceipt :one
insert into b2b.receipts (business_id, source, payment_id, provider, provider_reference, amount_kobo, unapplied_kobo, narration,
  refund_id, recorded_by, note, received_at)
values ($1, $2, $3, $4, $5, $6, $6, $7, $8, $9, $10, coalesce(sqlc.narg('received_at')::timestamptz, now()))
on conflict (provider, provider_reference) do nothing
returning *;

-- name: B2BReceiptByReference :one
select * from b2b.receipts where provider = $1 and provider_reference = $2;

-- name: B2BOpenInvoicesForUpdate :many
select * from finance.invoices where business_id = $1 and status in ('issued', 'partially_paid', 'overdue') order by issued_at, invoice_number for update;

-- name: B2BApplyToInvoice :one
update finance.invoices set amount_paid_kobo = amount_paid_kobo + @amount::bigint, updated_at = now(),
  status = case when amount_paid_kobo + @amount::bigint >= total_kobo then 'paid' when status = 'overdue' then 'overdue' else 'partially_paid' end
where id = $1 returning *;

-- name: B2BAddAllocation :exec
insert into b2b.invoice_allocations (receipt_id, invoice_id, amount_kobo) values ($1, $2, $3)
on conflict (receipt_id, invoice_id) do update set amount_kobo = b2b.invoice_allocations.amount_kobo + excluded.amount_kobo;

-- name: B2BSetUnapplied :exec
update b2b.receipts set unapplied_kobo = $2 where id = $1;

-- name: B2BUnappliedReceipts :many
select * from b2b.receipts where business_id = $1 and unapplied_kobo > 0 order by received_at for update;

-- name: B2BReceipts :many
select r.*, coalesce((select string_agg(i.invoice_number, ', ' order by i.invoice_number) from b2b.invoice_allocations a
  join finance.invoices i on i.id = a.invoice_id where a.receipt_id = r.id), '')::text as invoices
from b2b.receipts r where r.business_id = $1 order by r.received_at desc limit 200;
