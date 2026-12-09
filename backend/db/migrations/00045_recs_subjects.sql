-- Recommendations, M7 follow-up: pseudonymised exports to the recommender and personal shelves.
-- The recommender only ever sees subject ids: an HMAC of the user id under RECS_PSEUDONYM_KEY,
-- which never leaves Go. This table maps them back when personal candidates are imported, and
-- goes with the account (on delete cascade), so a deleted user's id can never be resolved again.

-- +goose Up
create table personalisation.rec_subjects (
  subject_id  text primary key check (subject_id ~ '^[A-Za-z0-9_-]{16,64}$'),
  user_id     uuid not null unique references identity.users (id) on delete cascade,
  created_at  timestamptz not null default now()
);
comment on table personalisation.rec_subjects is '[personalisation] Pseudonymous subject id sent to the recommender for each consented user, and the user it stands for. Only Go reads it.';

-- Personal candidates are looked up by user for the active version.
create index rec_subject_candidates_user_idx on personalisation.rec_subject_candidates (user_id, model_version_id, rank);

-- Export pages walk events by id; personal shelves read a signed-in user's recent views.
create index user_events_export_idx on personalisation.user_events (id) where product_id is not null;
create index user_events_user_recent_idx on personalisation.user_events (user_id, occurred_at) where user_id is not null;

-- +goose Down
drop index if exists personalisation.user_events_user_recent_idx;
drop index if exists personalisation.user_events_export_idx;
drop index if exists personalisation.rec_subject_candidates_user_idx;
drop table if exists personalisation.rec_subjects;
