-- Analytics, M7 slice 3: the reports read orders by date and events by type within a date
-- range. These indexes keep those reads off full scans as the tables grow.

-- +goose Up
create index orders_placed_at_idx on sales.orders (placed_at);
create index user_events_type_received_idx on personalisation.user_events (event_type, received_at);

-- +goose Down
drop index if exists personalisation.user_events_type_received_idx;
drop index if exists sales.orders_placed_at_idx;
