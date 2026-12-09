-- Recommendations, M7 slice 4: Go pulls finished results from the recommender's API (owner
-- decision 2026-10-06). Each pulled result set carries the recommender's own version id, so a
-- result is imported once; every pull attempt is recorded for the IT health screen.

-- +goose Up
alter table personalisation.rec_model_versions add column source_version text;
create unique index rec_model_versions_source_version_key on personalisation.rec_model_versions (source_version) where source_version is not null;

create table personalisation.rec_import_runs (
  id              uuid primary key default gen_random_uuid(),
  started_at      timestamptz not null default now(),
  finished_at     timestamptz,
  status          text not null default 'running' check (status in ('running', 'imported', 'up_to_date', 'rejected', 'failed')),
  source_version  text,
  rows_imported   integer not null default 0 check (rows_imported >= 0),
  rows_dropped    integer not null default 0 check (rows_dropped >= 0),
  detail          text,
  check (status = 'running' or finished_at is not null)
);
comment on table personalisation.rec_import_runs is '[personalisation] One row per pull from the recommender: outcome, counts and the reason for a rejection or failure (no personal data).';
create index rec_import_runs_started_idx on personalisation.rec_import_runs (started_at desc);

-- +goose Down
drop table if exists personalisation.rec_import_runs;
drop index if exists personalisation.rec_model_versions_source_version_key;
alter table personalisation.rec_model_versions drop column if exists source_version;
