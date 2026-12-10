-- Recommendations: shelves served by Go from imported results, with rule-based fallbacks.
-- Only retail, in-stock, catalogue products (cars live in their own module and never appear).

-- name: RecsActiveVersion :one
select id, trained_at, activated_at, source_version
from personalisation.rec_model_versions
where model_kind = 'hybrid' and status = 'active';

-- name: RecsSummaries :many
select s.product_id, s.slug, s.title, b.name as brand_name, s.min_price_kobo, s.compare_at_kobo, s.promo_price_kobo,
       s.discount_pct, s.offer_count, s.conditions, s.seller_types, s.in_stock, s.stock_band,
       coalesce(s.rating_avg, 0)::float8 as rating_avg, s.rating_count
from catalog.product_offer_summary s
left join catalog.brands b on b.id = s.brand_id
where s.channel = 'retail' and s.in_stock and s.product_id = any(@ids::uuid[]);

-- name: RecsProductBySlug :one
select p.id
from catalog.products p
join catalog.categories c on c.id = p.category_id
where p.slug = @slug and p.status = 'active' and c.kind = 'product';

-- name: RecsNeighbours :many
select n.neighbour_product_id
from personalisation.rec_item_neighbours n
where n.model_version_id = @model_version_id and n.kind = @kind and n.product_id = @product_id
order by n.rank
limit @max_rows;

-- name: RecsSimilarRules :many
-- Shares the anchor's category or its parent. category_ids include parents, so the deepest match
-- ranks first; then same brand, a damped rating and recent sales.
select s.product_id
from catalog.product_offer_summary s
join catalog.product_offer_summary a on a.product_id = @product_id and a.channel = 'retail'
where s.channel = 'retail' and s.in_stock and s.product_id <> a.product_id
  -- At least the anchor's parent category in common (siblings count; cousins don't).
  and cardinality(array(select unnest(s.category_ids) intersect select unnest(a.category_ids)))
      >= greatest(1, cardinality(a.category_ids) - 1)
order by cardinality(array(select unnest(s.category_ids) intersect select unnest(a.category_ids))) desc,
         (s.brand_id is not distinct from a.brand_id) desc,
         (coalesce(s.rating_avg, 4.2) * s.rating_count + 4.2 * 20) / (s.rating_count + 20) desc,
         s.sales_30d desc, s.product_id
limit @max_rows;

-- name: RecsBoughtTogetherRules :many
-- Products in the same paid orders as the anchor over the last 180 days.
with anchor_orders as (
  select distinct l.order_id
  from sales.order_lines l
  join catalog.product_variants v on v.id = l.variant_id
  join sales.orders o on o.id = l.order_id
  where v.product_id = @product_id and l.cancelled_at is null
    and o.status not in ('pending_payment', 'cancelled') and o.placed_at >= now() - interval '180 days'
)
select v.product_id
from sales.order_lines l
join anchor_orders ao on ao.order_id = l.order_id
join catalog.product_variants v on v.id = l.variant_id
where v.product_id <> @product_id and l.cancelled_at is null
group by v.product_id
order by count(distinct l.order_id) desc, v.product_id
limit @max_rows;

-- name: RecsTrendingRules :many
select s.product_id
from catalog.product_offer_summary s
where s.channel = 'retail' and s.in_stock
  and (sqlc.narg('category_slug')::text is null
       or exists (select 1 from catalog.categories c where c.slug = sqlc.narg('category_slug')::text and c.id = any(s.category_ids)))
order by s.sales_30d desc, s.rating_count desc, s.product_id
limit @max_rows;

-- name: RecsImportedPopularity :many
-- Imported 7-day popularity: site-wide when neither filter is given, else for that category (by
-- slug) or that state. An unknown slug or state returns nothing, so the caller falls back.
select p.product_id
from personalisation.rec_popularity p
where p."window" = '7d' and p.computed_at >= @fresh_after
  and (case when sqlc.narg('category_slug')::text is null then p.category_id is null
            else p.category_id = (select c.id from catalog.categories c where c.slug = sqlc.narg('category_slug')::text) end)
  and p.state_code is not distinct from sqlc.narg('state_code')::text
order by p.rank
limit @max_rows;

-- name: RecsKnownCategories :many
-- Which of these ids are product categories (imported category popularity refers to them).
select c.id from catalog.categories c where c.id = any(@ids::uuid[]) and c.kind = 'product';

-- name: RecsStateCodes :many
select code from identity.nigerian_states;

-- name: RecsOverrides :many
-- Active staff pins and blocks for a shelf (anchor-specific ones and shelf-wide ones).
select o.product_id, o.action
from personalisation.rec_overrides o
where o.surface = @surface
  and (o.anchor_product_id is null or o.anchor_product_id = sqlc.narg('anchor_product_id')::uuid)
  and o.starts_at <= now() and (o.ends_at is null or o.ends_at > now())
order by o.created_at;

-- Imports ---------------------------------------------------------------------------------

-- name: RecsStartRun :one
insert into personalisation.rec_import_runs default values returning id;

-- name: RecsFinishRun :exec
update personalisation.rec_import_runs
set finished_at = now(), status = @status, source_version = sqlc.narg('source_version'),
    rows_imported = @rows_imported, rows_dropped = @rows_dropped, detail = sqlc.narg('detail')
where id = @id;

-- name: RecsRecentRuns :many
select * from personalisation.rec_import_runs order by started_at desc limit @max_rows;

-- name: RecsPruneRuns :exec
delete from personalisation.rec_import_runs where started_at < now() - interval '30 days';

-- name: RecsVersionKnown :one
select exists (select 1 from personalisation.rec_model_versions where source_version = @source_version);

-- name: RecsCatalogueProducts :many
-- Which of these ids are live catalogue products (not vehicles, not archived).
select p.id
from catalog.products p
join catalog.categories c on c.id = p.category_id
where p.id = any(@ids::uuid[]) and c.kind = 'product' and p.status = 'active';

-- name: RecsInsertVersion :one
insert into personalisation.rec_model_versions (model_kind, status, trained_at, data_cutoff, code_version, metrics, row_counts, source_version)
values ('hybrid', 'staged', @trained_at, @data_cutoff, @code_version, @metrics, @row_counts, @source_version)
returning id;

-- name: RecsCopyNeighbours :copyfrom
insert into personalisation.rec_item_neighbours (model_version_id, kind, product_id, neighbour_product_id, score, rank)
values (@model_version_id, @kind, @product_id, @neighbour_product_id, @score, @rank);

-- name: RecsClearPopularity :exec
delete from personalisation.rec_popularity;

-- name: RecsCopyPopularity :copyfrom
insert into personalisation.rec_popularity (computed_at, "window", category_id, state_code, product_id, score, rank)
values (@computed_at, @popularity_window, @category_id, @state_code, @product_id, @score, @rank);

-- name: RecsRetireActive :exec
update personalisation.rec_model_versions set status = 'retired' where model_kind = 'hybrid' and status = 'active';

-- name: RecsActivate :exec
update personalisation.rec_model_versions set status = 'active', activated_at = now() where id = @id;

-- name: RecsPruneRetired :exec
-- Keep the most recent retired version for rollback; drop older ones (their rows cascade).
delete from personalisation.rec_model_versions
where model_kind = 'hybrid' and status in ('retired', 'failed')
  and id not in (select id from personalisation.rec_model_versions where model_kind = 'hybrid' and status = 'retired'
                 order by activated_at desc nulls last limit 1);

-- Exports to the recommender (pseudonymised; docs/recommendations.md §4.2) ------------------

-- name: RecsExportCatalogue :many
-- One page of live retail catalogue products (never vehicles), with flattened specs.
select s.product_id, p.category_id, s.category_ids, b.name as brand_name, s.title, s.attrs,
       s.min_price_kobo, coalesce(s.rating_avg, 0)::float8 as rating_avg, s.rating_count, s.in_stock,
       s.seller_types, s.conditions, p.created_at
from catalog.product_offer_summary s
join catalog.products p on p.id = s.product_id
join catalog.categories c on c.id = p.category_id
left join catalog.brands b on b.id = s.brand_id
where s.channel = 'retail' and p.status = 'active' and c.kind = 'product' and s.product_id > @after_id
order by s.product_id
limit @max_rows;

-- name: RecsExportEvents :many
-- One page of product events after a cursor. person_id is the signed-in user (directly or through
-- the identity link) and personal says whether their latest personalisation consent is granted.
select e.id, e.occurred_at, e.event_type, e.product_id::uuid as product_id, e.anonymous_id, e.session_id, e.state_code,
       -- The nil uuid stands for a guest (sqlc types coalesce as non-null).
       coalesce(e.user_id, il.user_id, '00000000-0000-0000-0000-000000000000'::uuid) as person_id,
       coalesce((select ct.granted from identity.consents ct
                 where ct.user_id = coalesce(e.user_id, il.user_id) and ct.purpose = 'personalisation'
                 order by ct.recorded_at desc limit 1), false)::bool as personal
from personalisation.user_events e
left join personalisation.identity_links il on il.anonymous_id = e.anonymous_id
join catalog.products p on p.id = e.product_id
join catalog.categories c on c.id = p.category_id and c.kind = 'product'
where e.id > @after_id and e.product_id is not null
  and e.received_at >= @since and e.occurred_at >= @since and e.occurred_at < @until
  and e.event_type in ('product_view', 'add_to_cart', 'save', 'begin_checkout', 'purchase', 'rec_click', 'search_click')
order by e.id
limit @max_rows;

-- name: RecsExportImpressions :many
-- One page of shelf impressions after a cursor, for training the ranker: only signed-in shoppers
-- whose latest personalisation consent is granted (the ranker learns per person). clicked says
-- whether the same visitor opened that product from that same shelf response.
select e.id, e.occurred_at, e.anonymous_id, e.rec_request_id::text as rec_request_id, e.surface::text as surface,
       e.product_id::uuid as product_id, coalesce(e.position, 0)::int as position, coalesce(e.strategy, '')::text as strategy,
       coalesce(e.user_id, il.user_id)::uuid as person_id,
       exists (select 1 from personalisation.user_events k
               where k.event_type = 'rec_click' and k.rec_request_id = e.rec_request_id
                 and k.product_id = e.product_id and k.anonymous_id = e.anonymous_id
                 and k.received_at >= @since) as clicked
from personalisation.user_events e
left join personalisation.identity_links il on il.anonymous_id = e.anonymous_id
join catalog.products p on p.id = e.product_id
join catalog.categories c on c.id = p.category_id and c.kind = 'product'
where e.id > @after_id and e.product_id is not null and e.event_type = 'rec_impression'
  and e.rec_request_id is not null and e.surface is not null
  and e.received_at >= @since and e.occurred_at >= @since and e.occurred_at < @until
  and coalesce(e.user_id, il.user_id) is not null
  and coalesce((select ct.granted from identity.consents ct
                where ct.user_id = coalesce(e.user_id, il.user_id) and ct.purpose = 'personalisation'
                order by ct.recorded_at desc limit 1), false)
order by e.id
limit @max_rows;

-- name: RecsExportOrderLines :many
-- One page of paid orders (by order id) with their catalogue lines and the buyer's
-- personalisation consent. Every order in the page returns at least one row (product_id nil when
-- it has no catalogue lines, e.g. a car), so the caller's cursor always moves on.
with page as (
  select o.id, o.placed_at, o.customer_user_id
  from sales.orders o
  where o.id > @after_id and o.status not in ('pending_payment', 'cancelled')
    and o.placed_at >= @since and o.placed_at < @until
  order by o.id
  limit @max_orders
)
select pg.id as order_id, pg.placed_at, pg.customer_user_id,
       coalesce(x.product_id, '00000000-0000-0000-0000-000000000000'::uuid) as product_id, coalesce(x.quantity, 0)::int as quantity,
       coalesce((select ct.granted from identity.consents ct
                 where ct.user_id = pg.customer_user_id and ct.purpose = 'personalisation'
                 order by ct.recorded_at desc limit 1), false)::bool as personal
from page pg
left join lateral (
  select v.product_id, sum(l.quantity)::int as quantity
  from sales.order_lines l
  join catalog.product_variants v on v.id = l.variant_id
  join catalog.products p on p.id = v.product_id
  join catalog.categories c on c.id = p.category_id and c.kind = 'product'
  where l.order_id = pg.id and l.cancelled_at is null
  group by v.product_id
) x on true
order by pg.id, x.product_id;

-- name: RecsUpsertSubjects :exec
-- Records the subject id sent for each consented user. A rotated key replaces the old id.
insert into personalisation.rec_subjects (subject_id, user_id)
select unnest(@subject_ids::text[]), unnest(@user_ids::uuid[])
on conflict (user_id) do update set subject_id = excluded.subject_id
where personalisation.rec_subjects.subject_id <> excluded.subject_id;

-- Personal shelves ----------------------------------------------------------------------------

-- name: RecsResolveSubjects :many
-- Subject ids that still stand for an active user who consents to personalisation now.
select s.subject_id, s.user_id
from personalisation.rec_subjects s
join identity.users u on u.id = s.user_id and u.status = 'active'
where s.subject_id = any(@subject_ids::text[])
  and coalesce((select ct.granted from identity.consents ct
                where ct.user_id = s.user_id and ct.purpose = 'personalisation'
                order by ct.recorded_at desc limit 1), false);

-- name: RecsCopySubjectCandidates :copyfrom
insert into personalisation.rec_subject_candidates (model_version_id, user_id, product_id, score, rank)
values (@model_version_id, @user_id, @product_id, @score, @rank);

-- name: RecsCopyItemVectors :copyfrom
insert into personalisation.rec_item_vectors (model_version_id, product_id, vector)
values (@model_version_id, @product_id, @vector);

-- name: RecsSubjectCandidates :many
select c.product_id
from personalisation.rec_subject_candidates c
where c.model_version_id = @model_version_id and c.user_id = @user_id
order by c.rank
limit @max_rows;

-- name: RecsRecentlyViewed :many
-- A signed-in user's latest distinct product views and cart adds (last 30 days), newest first.
select e.product_id::uuid as product_id
from personalisation.user_events e
where e.user_id = @user_id and e.product_id is not null
  and e.event_type in ('product_view', 'add_to_cart', 'save')
  and e.received_at >= now() - interval '30 days'
group by e.product_id
order by max(e.occurred_at) desc
limit @max_rows;

-- name: RecsItemVectors :many
select v.product_id, v.vector
from personalisation.rec_item_vectors v
where v.model_version_id = @model_version_id and v.product_id = any(@ids::uuid[]);

-- name: RecsSubjectOf :one
select subject_id from personalisation.rec_subjects where user_id = @user_id;

-- name: RecsCompatibleAccessories :many
-- Verified accessories for a device, oldest pair first (catalogue team's curation order).
select c.accessory_product_id from catalog.product_compatibility c
join catalog.products p on p.id = c.accessory_product_id
where c.device_product_id = @product_id and c.verified and p.status = 'active'
order by c.created_at
limit @max_rows;
