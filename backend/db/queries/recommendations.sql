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
select p.product_id
from personalisation.rec_popularity p
where p."window" = '7d' and p.category_id is null and p.state_code is null
  and p.computed_at >= @fresh_after
order by p.rank
limit @max_rows;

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
