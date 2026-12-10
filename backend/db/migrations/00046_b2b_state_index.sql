-- Every foreign key gets an index (docs/database/tools/generate.sh checks this). 00038 added
-- b2b.businesses.state_code without one, so deleting or re-keying a state, and staff filters
-- by state, would scan every business.

-- +goose Up
create index businesses_state_code_idx on b2b.businesses (state_code);

-- +goose Down
drop index if exists b2b.businesses_state_code_idx;
