import type { Metadata } from "next";
import { connection } from "next/server";
import { notFound } from "next/navigation";

import { Status, Table, humanise } from "@techshop/ui/components";

import { newKey } from "@/features/business/actions";
import {
  AcceptQuoteForm,
  DeclineQuote,
} from "@/features/business/components/AccountForms";
import {
  AccountShell,
  tone,
} from "@/features/business/components/AccountShell";
import {
  addresses,
  business,
  credit,
  quote,
  states,
} from "@/features/business/server";
import { bff } from "@/lib/bff";
import { formatDate, formatKobo } from "@/lib/format";

export const metadata: Metadata = {
  title: "Quote | TechShop Wholesale & Retail",
  robots: { index: false },
};

export default async function QuotePage(
  props: PageProps<"/account/[id]/quotes/[number]">,
) {
  await connection();
  const { id, number } = await props.params;
  if (!/^QT-\d{1,12}$/.test(number)) notFound();
  await bff.requireSession(`/account/${id}/quotes/${number}`);
  const biz = await business(id);
  const q = await quote(id, number);
  const open = q.status === "sent" && biz.status === "active";
  const [addr, st, cr, key] = open
    ? await Promise.all([addresses(), states(), credit(id), newKey()])
    : [[], [], null, ""];
  const lines = q.lines ?? [];
  return (
    <AccountShell biz={biz} current="/quotes" title={`Quote ${q.number}`}>
      <div className="cluster">
        <Status label={humanise(q.status)} tone={tone(q.status)} />
        {q.validUntil ? (
          <span className="text-sm text-muted">
            Valid until {formatDate(q.validUntil)}
          </span>
        ) : null}
        {q.orderNumber ? (
          <span className="text-sm">Order {q.orderNumber}</span>
        ) : null}
      </div>
      {q.status === "requested" || q.status === "drafting" ? (
        <p className="text-muted">
          We’re pricing this request. You’ll get a message when the quote is
          ready.
        </p>
      ) : null}
      {q.declineReason ? (
        <p className="text-muted">Declined: {q.declineReason}</p>
      ) : null}
      <Table
        caption="Quoted items"
        rows={lines}
        rowKey={(l) => l.id}
        columns={[
          {
            label: "Item",
            cell: (l) =>
              l.productName
                ? `${l.productName}${l.variantName ? `, ${l.variantName}` : ""}`
                : l.description,
          },
          { label: "Quantity", cell: (l) => l.quantity, numeric: true },
          {
            label: "Unit price",
            cell: (l) => (l.unitPriceKobo ? formatKobo(l.unitPriceKobo) : ""),
            numeric: true,
          },
          {
            label: "Line total",
            cell: (l) => (l.lineTotalKobo ? formatKobo(l.lineTotalKobo) : ""),
            numeric: true,
          },
        ]}
      />
      {q.totalKobo ? (
        <dl
          className="card stack stack--sm tabular-nums"
          style={{ maxWidth: "24rem", marginInlineStart: "auto" }}
        >
          <div className="cluster cluster--between">
            <dt>Items</dt>
            <dd>{formatKobo(q.itemsKobo ?? 0)}</dd>
          </div>
          <div className="cluster cluster--between">
            <dt>Delivery</dt>
            <dd>{formatKobo(q.deliveryFeeKobo ?? 0)}</dd>
          </div>
          <div className="cluster cluster--between">
            <dt>VAT included</dt>
            <dd>{formatKobo(q.vatKobo ?? 0)}</dd>
          </div>
          <div className="cluster cluster--between">
            <dt>
              <strong>Total</strong>
            </dt>
            <dd>
              <strong>{formatKobo(q.totalKobo)}</strong>
            </dd>
          </div>
        </dl>
      ) : null}
      {q.staffNote ? <p className="card">{q.staffNote}</p> : null}
      {open ? (
        <section className="card card--roomy stack" aria-labelledby="accept">
          <h2 id="accept" className="text-xl">
            Accept this quote
          </h2>
          <AcceptQuoteForm
            businessId={id}
            number={q.number}
            addresses={addr.map((a) => ({
              id: a.id,
              recipientName: a.recipientName,
              line1: a.line1,
              city: a.city,
              stateCode: a.stateCode,
            }))}
            states={st}
            creditAvailable={
              cr?.status === "approved" &&
              cr.availableKobo >= (q.totalKobo ?? 0)
            }
            idempotencyKey={key}
          />
          <DeclineQuote businessId={id} number={q.number} />
        </section>
      ) : null}
    </AccountShell>
  );
}
