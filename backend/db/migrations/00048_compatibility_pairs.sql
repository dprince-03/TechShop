-- One row per accessory and device pair, so staff can't add the same "fits" twice. The catalogue
-- team maintains pairs; only verified pairs reach shoppers (docs/plan.md 2026-12-10).

-- +goose Up
create unique index product_compatibility_pair_uniq on catalog.product_compatibility (device_product_id, accessory_product_id)
  where device_product_id is not null;

-- +goose Down
drop index catalog.product_compatibility_pair_uniq;
