-- Cars: staff car listings with photos, documents and inspections; public car pages; viewing
-- bookings and financing enquiries (M7 slice 2).

-- name: CarsCreate :one
insert into cars.car_listings (slug, seller_id, make, model, year, trim, body_type, transmission, fuel_type,
  mileage_km, condition, vin, colour, state_code, city, price_kobo, description, listed_by)
values (@slug, @seller_id, @make, @model, @year, sqlc.narg('trim'), sqlc.narg('body_type'), @transmission,
  sqlc.narg('fuel_type'), @mileage_km, @condition, sqlc.narg('vin'), sqlc.narg('colour'), @state_code, @city,
  @price_kobo, sqlc.narg('description'), @listed_by)
returning *;

-- name: CarsUpdate :one
-- Facts and price. The slug and seller never change once listed.
update cars.car_listings set make = @make, model = @model, year = @year, trim = sqlc.narg('trim'),
  body_type = sqlc.narg('body_type'), transmission = @transmission, fuel_type = sqlc.narg('fuel_type'),
  mileage_km = @mileage_km, condition = @condition, vin = sqlc.narg('vin'), colour = sqlc.narg('colour'),
  state_code = @state_code, city = @city, price_kobo = @price_kobo, description = sqlc.narg('description')
where id = @id and status not in ('sold')
returning *;

-- name: CarsSlugTaken :one
select exists (select 1 from cars.car_listings where slug = $1);

-- name: CarsForUpdate :one
select * from cars.car_listings where id = $1 for update;

-- name: CarsSetStatus :one
update cars.car_listings set status = @status,
  published_at = case when @status::text = 'active' and published_at is null then now() else published_at end,
  sold_at = case when @status::text = 'sold' then now() else sold_at end
where id = @id returning *;

-- name: CarsStaffGet :one
select c.*, s.display_name as seller_name,
       coalesce((select coalesce(nullif(trim(coalesce(u.first_name, '') || ' ' || coalesce(u.last_name, '')), ''), 'Staff')
          from identity.users u where u.id = c.listed_by), '')::text as listed_by_name
from cars.car_listings c join sellers.sellers s on s.id = c.seller_id
where c.id = $1;

-- name: CarsStaffList :many
-- The staff list: one status (or all), newest first, with what each listing still needs.
select c.id, c.reference, c.slug, c.make, c.model, c.year, c.condition, c.price_kobo, c.status, c.city,
       c.state_code, c.created_at, c.published_at, s.display_name as seller_name,
       (select count(*) from cars.car_images i where i.car_listing_id = c.id)::int as photos,
       (select count(*) from cars.viewing_bookings b where b.car_listing_id = c.id and b.status in ('requested', 'confirmed'))::int as open_viewings
from cars.car_listings c join sellers.sellers s on s.id = c.seller_id
where (sqlc.narg('status')::text is null or c.status = sqlc.narg('status'))
  and (sqlc.narg('q')::text is null or c.reference ilike sqlc.narg('q') || '%'
       or (c.make || ' ' || c.model) ilike '%' || sqlc.narg('q') || '%')
order by c.created_at desc
limit 200;

-- name: CarsSellers :many
-- Who a car can be listed for: TechShop itself and active marketplace sellers.
select id, display_name, type from sellers.sellers where status = 'active' order by type <> 'first_party', display_name;

-- name: CarsSellerActive :one
select exists (select 1 from sellers.sellers where id = $1 and status = 'active');

-- name: CarsAddImage :one
insert into cars.car_images (car_listing_id, file_id, alt, position)
values (@car_listing_id, @file_id, @alt,
  coalesce((select max(position) + 1 from cars.car_images where car_listing_id = @car_listing_id), 0))
returning *;

-- name: CarsRemoveImage :execrows
delete from cars.car_images where id = $1 and car_listing_id = $2;

-- name: CarsImages :many
select i.id, i.file_id, i.alt, i.position, f.storage_key, f.status as file_status
from cars.car_images i join platform.files f on f.id = i.file_id
where i.car_listing_id = $1 order by i.position, i.id;

-- name: CarsAddDocument :one
insert into cars.car_documents (car_listing_id, kind, file_id, uploaded_by) values ($1, $2, $3, $4) returning *;

-- name: CarsDocumentForUpdate :one
select * from cars.car_documents where id = $1 and car_listing_id = $2 for update;

-- name: CarsVerifyDocument :one
update cars.car_documents set verified_by = $2, verified_at = now() where id = $1 and verified_at is null returning *;

-- name: CarsRemoveDocument :execrows
delete from cars.car_documents where id = $1 and car_listing_id = $2 and verified_at is null;

-- name: CarsDocuments :many
select d.id, d.kind, d.file_id, d.verified_at, d.created_at, f.original_name,
       coalesce((select coalesce(nullif(trim(coalesce(u.first_name, '') || ' ' || coalesce(u.last_name, '')), ''), 'Staff')
          from identity.users u where u.id = d.verified_by), '')::text as verified_by_name
from cars.car_documents d join platform.files f on f.id = d.file_id
where d.car_listing_id = $1 order by d.kind;

-- name: CarsAddInspection :one
insert into cars.car_inspections (car_listing_id, inspector_id, status, checklist, inspected_at)
values ($1, $2, $3, $4, now()) returning *;

-- name: CarsLatestInspection :one
select i.id, i.status, i.checklist, i.inspected_at, i.created_at,
       coalesce((select coalesce(nullif(trim(coalesce(u.first_name, '') || ' ' || coalesce(u.last_name, '')), ''), 'Staff')
          from identity.users u where u.id = i.inspector_id), '')::text as inspector_name
from cars.car_inspections i where i.car_listing_id = $1 order by i.created_at desc limit 1;

-- name: CarsPublicList :many
-- Cars the public can see (active and reserved), filtered and sorted. count(*) over () gives the total.
select c.id, c.slug, c.make, c.model, c.year, c.trim, c.body_type, c.transmission, c.fuel_type, c.mileage_km,
       c.condition, c.city, c.state_code, c.price_kobo, c.status, s.display_name as seller_name, s.type as seller_type,
       coalesce((select f.storage_key from cars.car_images i join platform.files f on f.id = i.file_id
          where i.car_listing_id = c.id and f.status = 'ready' order by i.position limit 1), '')::text as cover_key,
       exists (select 1 from cars.car_inspections x where x.car_listing_id = c.id and x.status in ('passed', 'passed_with_notes')) as inspected,
       count(*) over ()::int as total
from cars.car_listings c join sellers.sellers s on s.id = c.seller_id
where c.status in ('active', 'reserved')
  and (sqlc.narg('make')::text is null or lower(c.make) = lower(sqlc.narg('make')))
  and (sqlc.narg('condition')::text is null or c.condition = sqlc.narg('condition'))
  and (sqlc.narg('state_code')::text is null or c.state_code = sqlc.narg('state_code'))
  and (sqlc.narg('body_type')::text is null or c.body_type = sqlc.narg('body_type'))
  and (sqlc.narg('transmission')::text is null or c.transmission = sqlc.narg('transmission'))
  and (sqlc.narg('min_price')::bigint is null or c.price_kobo >= sqlc.narg('min_price'))
  and (sqlc.narg('max_price')::bigint is null or c.price_kobo <= sqlc.narg('max_price'))
order by c.status = 'reserved',
  case when @sort::text = 'price_asc' then c.price_kobo end asc,
  case when @sort::text = 'price_desc' then c.price_kobo end desc,
  case when @sort::text = 'year_desc' then c.year end desc,
  case when @sort::text = 'mileage_asc' then c.mileage_km end asc,
  c.published_at desc nulls last, c.id
limit @lim offset @off;

-- name: CarsPublicMakes :many
select c.make, count(*)::int as cars from cars.car_listings c where c.status in ('active', 'reserved')
group by c.make order by c.make;

-- name: CarsPublicBySlug :one
select c.*, s.display_name as seller_name, s.type as seller_type
from cars.car_listings c join sellers.sellers s on s.id = c.seller_id
where c.slug = $1 and c.status in ('active', 'reserved', 'sold');

-- name: CarsVerifiedDocumentKinds :many
select kind from cars.car_documents where car_listing_id = $1 and verified_at is not null order by kind;

-- name: CarsSimilar :many
-- Similar cars (recommendations.md similar_cars): same body type or make, year within 2 and price
-- within 20%, nearest price first.
select c.id, c.slug, c.make, c.model, c.year, c.mileage_km, c.condition, c.transmission, c.city, c.state_code,
       c.price_kobo, c.status,
       coalesce((select f.storage_key from cars.car_images i join platform.files f on f.id = i.file_id
          where i.car_listing_id = c.id and f.status = 'ready' order by i.position limit 1), '')::text as cover_key
from cars.car_listings c
where c.status = 'active' and c.id <> $1
  and (c.body_type = $2 or c.make = $3)
  and c.year between $4::int - 2 and $4::int + 2
  and c.price_kobo between ($5::bigint * 8 / 10) and ($5::bigint * 12 / 10)
order by abs(c.price_kobo - $5::bigint), c.id
limit 4;

-- name: CarsCreateViewing :one
insert into cars.viewing_bookings (car_listing_id, customer_user_id, name, phone, preferred_date, slot, notes)
values ($1, $2, $3, $4, $5, $6, $7) returning *;

-- name: CarsViewings :many
select b.id, b.reference, b.name, b.phone, b.preferred_date, b.slot, b.notes, b.status, b.staff_note, b.created_at,
       c.id as car_id, c.reference as car_reference, c.year, c.make, c.model, c.city
from cars.viewing_bookings b join cars.car_listings c on c.id = b.car_listing_id
where (sqlc.narg('status')::text is null or b.status = sqlc.narg('status'))
  and (sqlc.narg('car_id')::uuid is null or b.car_listing_id = sqlc.narg('car_id'))
order by b.preferred_date, b.created_at
limit 200;

-- name: CarsViewingForUpdate :one
select b.*, c.year, c.make, c.model from cars.viewing_bookings b join cars.car_listings c on c.id = b.car_listing_id
where b.id = $1 for update of b;

-- name: CarsSetViewing :one
update cars.viewing_bookings set status = @status, handled_by = @handled_by, staff_note = coalesce(sqlc.narg('staff_note'), staff_note)
where id = @id returning *;

-- name: CarsOpenViewingsForPhone :one
-- Open requests from one phone for one car (a second request for the same car is a repeat).
select count(*)::int from cars.viewing_bookings where car_listing_id = $1 and phone = $2 and status in ('requested', 'confirmed');

-- name: CarsCreateFinancing :one
insert into cars.financing_enquiries (car_listing_id, customer_user_id, name, phone, email, monthly_income_band,
  down_payment_kobo, share_consent)
values ($1, $2, $3, $4, $5, $6, $7, $8) returning *;

-- name: CarsFinancing :many
select e.id, e.name, e.phone, e.email, e.monthly_income_band, e.down_payment_kobo, e.share_consent, e.status,
       e.staff_note, e.created_at, c.id as car_id, c.reference as car_reference, c.year, c.make, c.model, c.price_kobo
from cars.financing_enquiries e join cars.car_listings c on c.id = e.car_listing_id
where (sqlc.narg('status')::text is null or e.status = sqlc.narg('status'))
order by e.created_at
limit 200;

-- name: CarsFinancingForUpdate :one
select * from cars.financing_enquiries where id = $1 for update;

-- name: CarsSetFinancing :one
update cars.financing_enquiries set status = @status, handled_by = @handled_by, staff_note = coalesce(sqlc.narg('staff_note'), staff_note)
where id = @id returning *;
