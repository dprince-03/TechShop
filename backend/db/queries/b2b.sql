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
