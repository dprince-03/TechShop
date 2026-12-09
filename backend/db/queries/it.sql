-- IT tools: feature flags and job health for staff with it.flags. Job errors are not returned:
-- their text can echo payloads, so the screen shows kinds, counts and times only.

-- name: ItListFlags :many
select f.key, f.description, f.enabled, f.updated_at,
       trim(coalesce(u.first_name, '') || ' ' || coalesce(u.last_name, ''))::text as updated_by_name
from platform.feature_flags f
left join identity.users u on u.id = f.updated_by
order by f.key;

-- name: ItSetFlag :one
update platform.feature_flags set enabled = @enabled, updated_by = @updated_by
where key = @key
returning key, enabled;

-- name: ItFlagEnabled :one
select enabled from platform.feature_flags where key = @key;

-- name: ItJobProblems :many
-- Jobs that failed in the last 24 hours (retrying or given up), by kind.
select j.kind, j.state::text as state, count(*)::int as jobs, max(j.attempted_at)::timestamptz as last_attempt
from river.river_job j
where j.state in ('retryable', 'discarded') and j.attempted_at >= now() - interval '24 hours'
group by j.kind, j.state
order by jobs desc, j.kind
limit 50;

-- name: ItJobBacklog :one
-- Jobs waiting to run, and how long the oldest has waited.
select count(*)::int as waiting,
       coalesce(extract(epoch from now() - min(j.scheduled_at)), 0)::float8 as oldest_seconds
from river.river_job j
where j.state = 'available' and j.scheduled_at <= now();
