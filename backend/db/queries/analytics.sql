-- Analytics (read-only aggregates; no names, phones or addresses).
-- "Sales" means orders that were paid or are being fulfilled: not waiting for payment and not
-- cancelled. Refunds are reported separately and not subtracted.

-- name: AnalyticsSalesByDay :many
select (o.placed_at at time zone 'Africa/Lagos')::date as day,
       o.channel,
       count(*)::int as orders,
       coalesce(sum(o.total_kobo), 0)::bigint as sales_kobo
from sales.orders o
where o.placed_at >= @from_at and o.placed_at < @to_at
  and o.status not in ('pending_payment', 'cancelled')
group by 1, 2
order by 1, 2;

-- name: AnalyticsRefunds :one
select count(*)::int as refunds, coalesce(sum(r.amount_kobo), 0)::bigint as refunded_kobo
from payments.refunds r
where r.created_at >= @from_at and r.created_at < @to_at and r.status = 'succeeded';

-- name: AnalyticsTopProducts :many
select l.variant_id, l.product_name, l.variant_name, l.sku,
       sum(l.quantity)::int as units,
       sum(l.line_total_kobo)::bigint as sales_kobo,
       count(distinct l.order_id)::int as orders
from sales.order_lines l
join sales.orders o on o.id = l.order_id
where o.placed_at >= @from_at and o.placed_at < @to_at
  and o.status not in ('pending_payment', 'cancelled')
  and l.cancelled_at is null
group by l.variant_id, l.product_name, l.variant_name, l.sku
order by sales_kobo desc, units desc
limit 10;

-- name: AnalyticsStockCover :many
-- Stock held in TechShop warehouses against the last 30 days of sales of the same variant and
-- condition. Only items that sold in that window (cover can't be computed otherwise).
with stock as (
  select il.variant_id, il.condition, sum(il.on_hand - il.reserved)::int as available
  from inventory.inventory_levels il
  group by il.variant_id, il.condition
), sold as (
  select l.variant_id, l.condition, sum(l.quantity)::int as units, min(l.product_name)::text as product_name,
         min(l.variant_name)::text as variant_name, min(l.sku)::text as sku
  from sales.order_lines l
  join sales.orders o on o.id = l.order_id
  where o.placed_at >= now() - interval '30 days'
    and o.status not in ('pending_payment', 'cancelled')
    and l.cancelled_at is null
  group by l.variant_id, l.condition
)
select s.variant_id, s.condition, s.product_name, s.variant_name, s.sku,
       s.units::int as sold_30d,
       coalesce(st.available, 0)::int as available
from sold s
left join stock st on st.variant_id = s.variant_id and st.condition = s.condition
order by coalesce(st.available, 0)::numeric / s.units, s.units desc
limit 20;

-- name: AnalyticsFunnel :many
-- Distinct visitors per step (consented tracking only, so these are lower bounds).
select e.event_type, count(distinct e.anonymous_id)::int as visitors
from personalisation.user_events e
where e.received_at >= @from_at and e.received_at < @to_at
  and e.event_type in ('product_view', 'add_to_cart', 'begin_checkout', 'purchase')
group by e.event_type;
