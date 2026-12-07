-- Purchasing: suppliers, purchase orders, goods receipts.

-- name: PurchasingCreateSupplier :one
insert into purchasing.suppliers (name, rc_number, contact_name, email, phone)
values ($1, $2, $3, $4, $5)
returning *;

-- name: PurchasingSuppliers :many
select * from purchasing.suppliers
where (sqlc.narg('status')::text is null or status = sqlc.narg('status'))
order by lower(name);

-- name: PurchasingGetSupplier :one
select * from purchasing.suppliers where id = $1;

-- name: PurchasingSetSupplierStatus :one
update purchasing.suppliers set status = $2 where id = $1 returning *;

-- name: PurchasingCreateOrder :one
insert into purchasing.purchase_orders (supplier_id, warehouse_id, expected_on, notes, created_by)
values ($1, $2, $3, $4, $5)
returning *;

-- name: PurchasingAddLine :one
insert into purchasing.purchase_order_lines (purchase_order_id, variant_id, condition, quantity_ordered, unit_cost_kobo)
values ($1, $2, $3, $4, $5)
returning *;

-- name: PurchasingSetTotal :one
update purchasing.purchase_orders po
set total_kobo = (select coalesce(sum(l.quantity_ordered * l.unit_cost_kobo), 0) from purchasing.purchase_order_lines l where l.purchase_order_id = po.id)
where po.id = $1
returning *;

-- name: PurchasingOrderByNumber :one
select * from purchasing.purchase_orders where po_number = $1;

-- name: PurchasingOrderForUpdate :one
select * from purchasing.purchase_orders where po_number = $1 for update;

-- name: PurchasingOrders :many
select po.*, s.name as supplier_name, w.name as warehouse_name
from purchasing.purchase_orders po
join purchasing.suppliers s on s.id = po.supplier_id
join inventory.warehouses w on w.id = po.warehouse_id
where (sqlc.narg('status')::text is null or po.status = sqlc.narg('status'))
  and (sqlc.narg('supplier_id')::uuid is null or po.supplier_id = sqlc.narg('supplier_id'))
order by po.created_at desc
limit 200;

-- name: PurchasingOrderLines :many
select l.*, v.sku, v.name as variant_name, v.is_serialised, p.name as product_name
from purchasing.purchase_order_lines l
join catalog.product_variants v on v.id = l.variant_id
join catalog.products p on p.id = v.product_id
where l.purchase_order_id = $1
order by p.name, v.name, l.condition;

-- name: PurchasingSubmit :one
update purchasing.purchase_orders
set status = sqlc.arg('status'), submitted_at = now(),
    sent_at = case when sqlc.arg('status')::text = 'sent' then now() end
where id = $1 and status = 'draft'
returning *;

-- name: PurchasingApprove :one
update purchasing.purchase_orders
set status = 'sent', approved_by = $2, approved_at = now(), sent_at = now()
where id = $1 and status = 'awaiting_approval'
returning *;

-- name: PurchasingReject :one
update purchasing.purchase_orders set status = 'draft', submitted_at = null
where id = $1 and status = 'awaiting_approval'
returning *;

-- name: PurchasingCancel :one
update purchasing.purchase_orders set status = 'cancelled', cancelled_at = now(), cancel_reason = $2
where purchasing.purchase_orders.id = $1 and status in ('draft', 'awaiting_approval', 'sent')
  and not exists (select 1 from purchasing.purchase_order_lines l where l.purchase_order_id = $1 and l.quantity_received > 0)
returning *;

-- name: PurchasingCreateReceipt :one
insert into purchasing.goods_receipts (purchase_order_id, received_by, notes)
values ($1, $2, $3)
returning *;

-- name: PurchasingAddReceiptLine :exec
insert into purchasing.goods_receipt_lines (goods_receipt_id, purchase_order_line_id, quantity)
values ($1, $2, $3);

-- name: PurchasingReceiveLine :one
update purchasing.purchase_order_lines set quantity_received = quantity_received + $2
where id = $1
returning *;

-- name: PurchasingSetReceivedStatus :one
update purchasing.purchase_orders po
set status = case when not exists (select 1 from purchasing.purchase_order_lines l where l.purchase_order_id = po.id and l.quantity_received < l.quantity_ordered)
                  then 'received' else 'partially_received' end
where po.id = $1
returning *;

-- name: PurchasingReceipts :many
select r.*, (u.first_name || ' ' || u.last_name)::text as received_by_name,
  coalesce((select sum(rl.quantity) from purchasing.goods_receipt_lines rl where rl.goods_receipt_id = r.id), 0)::int as units
from purchasing.goods_receipts r
join identity.users u on u.id = r.received_by
where r.purchase_order_id = $1
order by r.received_at;

-- name: PurchasingFindVariants :many
select v.id, v.sku, v.name as variant_name, v.is_serialised, p.name as product_name
from catalog.product_variants v
join catalog.products p on p.id = v.product_id
where v.sku ilike sqlc.arg('q')::text || '%' or p.name ilike '%' || sqlc.arg('q')::text || '%'
order by p.name, v.name
limit 20;
