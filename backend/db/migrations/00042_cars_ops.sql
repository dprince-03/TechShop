-- Cars, M7 slice 2: what the staff workflow and the public pages need on top of 00020.
-- Listings get a description and the dates of each step; viewings get a reference for the
-- customer's text; financing enquiries record whether the customer agreed to be referred
-- to a finance partner (NDPA: sharing needs its own consent). One document per kind.

-- +goose Up
alter table cars.car_listings
  add column description  text check (char_length(description) <= 4000),
  add column listed_by    uuid references identity.users (id),
  add column published_at timestamptz,
  add column sold_at      timestamptz,
  add constraint car_listings_body_type_check check (body_type is null or body_type in
    ('sedan', 'suv', 'hatchback', 'pickup', 'van', 'coupe', 'wagon', 'bus'));
create index car_listings_listed_by_idx on cars.car_listings (listed_by);
create index car_listings_status_idx on cars.car_listings (status, published_at desc);

alter table cars.car_documents
  add column uploaded_by uuid references identity.users (id),
  add column created_at  timestamptz not null default now(),
  add constraint car_documents_one_per_kind unique (car_listing_id, kind);
create index car_documents_uploaded_by_idx on cars.car_documents (uploaded_by);

alter table cars.car_images add constraint car_images_one_file unique (car_listing_id, file_id);

create sequence cars.viewing_ref_seq start 1001;
alter table cars.viewing_bookings
  add column reference  text not null unique default platform.next_ref('VW-', 'cars.viewing_ref_seq'),
  add column handled_by uuid references identity.users (id),
  add column staff_note text check (char_length(staff_note) <= 1000);
create index viewing_bookings_handled_by_idx on cars.viewing_bookings (handled_by);
create index viewing_bookings_status_idx on cars.viewing_bookings (status, preferred_date);

alter table cars.financing_enquiries
  add column share_consent boolean not null default false,
  add column handled_by    uuid references identity.users (id),
  add column staff_note    text check (char_length(staff_note) <= 1000),
  add constraint financing_referral_needs_consent check (status <> 'referred' or share_consent),
  add constraint financing_income_band_check check (monthly_income_band is null or monthly_income_band in
    ('under_250k', '250k_500k', '500k_1m', '1m_3m', 'over_3m'));
create index financing_enquiries_handled_by_idx on cars.financing_enquiries (handled_by);
create index financing_enquiries_status_idx on cars.financing_enquiries (status, created_at);

-- +goose Down
drop index if exists cars.financing_enquiries_status_idx, cars.financing_enquiries_handled_by_idx,
  cars.viewing_bookings_status_idx, cars.viewing_bookings_handled_by_idx,
  cars.car_documents_uploaded_by_idx, cars.car_listings_status_idx, cars.car_listings_listed_by_idx;
alter table cars.financing_enquiries
  drop constraint if exists financing_income_band_check,
  drop constraint if exists financing_referral_needs_consent,
  drop column if exists staff_note, drop column if exists handled_by, drop column if exists share_consent;
alter table cars.viewing_bookings
  drop column if exists staff_note, drop column if exists handled_by, drop column if exists reference;
drop sequence if exists cars.viewing_ref_seq;
alter table cars.car_images drop constraint if exists car_images_one_file;
alter table cars.car_documents
  drop constraint if exists car_documents_one_per_kind,
  drop column if exists created_at, drop column if exists uploaded_by;
alter table cars.car_listings
  drop constraint if exists car_listings_body_type_check,
  drop column if exists sold_at, drop column if exists published_at,
  drop column if exists listed_by, drop column if exists description;
