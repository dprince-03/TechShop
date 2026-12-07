import { notFound } from "next/navigation";
import { connection } from "next/server";

import { ApiError } from "@techshop/api-client";
import { Status, Table, humanise } from "@techshop/ui/components";

import { Details } from "@/components/Details";
import { PageHead } from "@/components/PageHead";
import {
  OrderActions,
  ReceiveForm,
} from "@/features/purchasing/components/OrderControls";
import { orderDetail } from "@/features/purchasing/server";
import { poTone } from "@/features/purchasing/status";
import { can, requireStaff } from "@/features/session/server";
import { formatDate, formatDateTime, formatKobo } from "@/lib/format";

export const metadata = { title: "Purchase order | TechShop Staff" };

export default async function PurchaseOrderPage(
  props: PageProps<"/purchasing/[number]">,
) {
  await connection();
  const me = await requireStaff("purchasing.view");
  const { number } = await props.params;
  const po = await orderDetail(number).catch((e) => {
    if (e instanceof ApiError && (e.status === 404 || e.status === 422))
      notFound();
    throw e;
  });
  const lines = po.lines ?? [];
  const receipts = po.receipts ?? [];
  const receivable =
    (po.status === "sent" || po.status === "partially_received") &&
    can(me, "purchasing.manage");
  return (
    <div className="stack stack--lg">
      <PageHead
        title={`Purchase order ${po.number}`}
        description={
          <>
            <Status label={humanise(po.status)} tone={poTone(po.status)} /> ·{" "}
            {po.supplierName} · {formatKobo(po.totalKobo)}
          </>
        }
      />
      <div className="grid" style={{ ["--grid-min" as string]: "22rem" }}>
        <section className="card stack" aria-label="Details">
          <Details
            items={[
              ["Raised", formatDateTime(po.createdAt)],
              [
                "Expected",
                po.expectedOn ? formatDate(po.expectedOn) : undefined,
              ],
              ["Needs finance approval", po.needsApproval ? "Yes" : "No"],
              ["Approved", po.approvedBy ? "Yes" : undefined],
              ["Sent", po.sentAt ? formatDateTime(po.sentAt) : undefined],
              ["Notes", po.notes],
              ["Cancelled because", po.cancelReason],
            ]}
          />
        </section>
        <section className="card stack" aria-label="Actions">
          {po.status === "awaiting_approval" &&
          !can(me, "purchasing.approve") ? (
            <p className="text-sm text-muted">
              Waiting for finance to approve. The person who raised it can’t
              approve it.
            </p>
          ) : null}
          <OrderActions
            number={po.number}
            status={po.status}
            canManage={can(me, "purchasing.manage")}
            canApprove={can(me, "purchasing.approve")}
            nothingReceived={lines.every((l) => l.quantityReceived === 0)}
          />
        </section>
      </div>
      <Table
        caption="Lines"
        rows={lines}
        rowKey={(l) => l.id}
        columns={[
          { label: "Item", cell: (l) => l.name },
          { label: "SKU", cell: (l) => l.sku },
          { label: "Condition", cell: (l) => humanise(l.condition) },
          { label: "Ordered", numeric: true, cell: (l) => l.quantityOrdered },
          { label: "Received", numeric: true, cell: (l) => l.quantityReceived },
          {
            label: "Unit cost",
            numeric: true,
            cell: (l) => formatKobo(l.unitCostKobo),
          },
          {
            label: "Line total",
            numeric: true,
            cell: (l) => formatKobo(l.unitCostKobo * l.quantityOrdered),
          },
        ]}
      />
      {receivable ? (
        <section className="stack" aria-labelledby="receive-title">
          <h2 id="receive-title" className="text-2xl">
            Book a delivery
          </h2>
          <ReceiveForm
            number={po.number}
            lines={lines.map((l) => ({
              id: l.id,
              name: l.name,
              sku: l.sku,
              serialised: l.serialised,
              ordered: l.quantityOrdered,
              received: l.quantityReceived,
            }))}
          />
        </section>
      ) : null}
      <Table
        caption="Deliveries"
        rows={receipts}
        rowKey={(r) => r.id}
        empty={{
          title: "Nothing delivered yet",
          body: "Each delivery booked against this order is listed here.",
        }}
        columns={[
          { label: "Received", cell: (r) => formatDateTime(r.receivedAt) },
          { label: "By", cell: (r) => r.receivedBy },
          { label: "Units", numeric: true, cell: (r) => r.units },
          { label: "Note", cell: (r) => r.notes ?? "—" },
        ]}
      />
    </div>
  );
}
