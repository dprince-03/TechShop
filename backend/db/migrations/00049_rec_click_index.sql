-- Recommendations, M7 follow-up: the impressions export labels each shelf impression with whether
-- the same visitor then opened that product from that shelf. This index finds the click by its
-- shelf request and product without scanning every click in the export window.

-- +goose Up
create index user_events_rec_click_idx on personalisation.user_events (rec_request_id, product_id)
  where event_type = 'rec_click';

-- +goose Down
drop index if exists personalisation.user_events_rec_click_idx;
