import type { Metadata } from "next";
import { connection } from "next/server";
import { notFound } from "next/navigation";

import { Status, Table, humanise } from "@techshop/ui/components";

import { newKey } from "@/features/business/actions";
import { PayInvoiceForm } from "@/features/business/components/AccountForms";
import {
  AccountShell,
  tone,
} from "@/features/business/components/AccountShell";
import { business, invoice } from "@/features/business/server";
import { bff } from "@/lib/bff";
import { formatDate, formatKobo } from "@/lib/format";

export const metadata: Metadata = {
  title: "Invoice | TechShop Wholesale & Retail",
  robots: { index: false },
};

export default async function InvoicePage(
  props: PageProps<"/account/[id]/invoices/[number]">,
) {
  await connection();
  const { id, number } = await props.params;
  if (!/^INV-\d{1,12}$/.test(number)) notFound();
  await bff.requireSession(`/account/${id}/invoices/${number}`);
  const biz = await business(id);
  const inv = await invoice(id, number);
  const payable =
    inv.balanceKobo > 0 &&
    ["issued", "partially_paid", "overdue"].includes(inv.status);
  const key = payable ? await newKey() : "";
  return (
    <AccountShell biz={biz} current="/invoices" title={`Invoice ${inv.number}`}>
      <div className="cluster">
        <Status label={humanise(inv.status)} tone={tone(inv.status)} />
        <span className="text-sm text-muted">
          Order {inv.orderNumber}, issued {formatDate(inv.issuedAt)}, due{" "}
          {formatDate(inv.dueAt)}
        </span>
        <a
          className="btn btn--secondary btn--sm"
          href={`/account/${id}/invoices/${inv.number}/pdf`}
        >
          Download PDF
        </a>
      </div>
      <Table
        caption="Invoice lines"
        rows={inv.lines ?? []}
        rowKey={(l) => `${l.sku}-${l.description}`}
        columns={[
          { label: "Item", cell: (l) => l.description },
          { label: "Quantity", cell: (l) => l.quantity, numeric: true },
          {
            label: "Unit price",
            cell: (l) => formatKobo(l.unitPriceKobo),
            numeric: true,
          },
          { label: "VAT", cell: (l) => formatKobo(l.vatKobo), numeric: true },
          {
            label: "Line total",
            cell: (l) => formatKobo(l.lineTotalKobo),
            numeric: true,
          },
        ]}
      />
      <dl
        className="card stack stack--sm tabular-nums"
        style={{ maxWidth: "24rem", marginInlineStart: "auto" }}
      >
        <div className="cluster cluster--between">
          <dt>Subtotal</dt>
          <dd>{formatKobo(inv.subtotalKobo)}</dd>
        </div>
        <div className="cluster cluster--between">
          <dt>Delivery</dt>
          <dd>{formatKobo(inv.deliveryFeeKobo ?? 0)}</dd>
        </div>
        <div className="cluster cluster--between">
          <dt>VAT</dt>
          <dd>{formatKobo(inv.vatKobo)}</dd>
        </div>
        <div className="cluster cluster--between">
          <dt>Total</dt>
          <dd>{formatKobo(inv.totalKobo)}</dd>
        </div>
        <div className="cluster cluster--between">
          <dt>Paid</dt>
          <dd>{formatKobo(inv.paidKobo)}</dd>
        </div>
        <div className="cluster cluster--between">
          <dt>
            <strong>Balance</strong>
          </dt>
          <dd>
            <strong>{formatKobo(inv.balanceKobo)}</strong>
          </dd>
        </div>
      </dl>
      {payable ? (
        <section className="card card--roomy stack" aria-labelledby="pay">
          <h2 id="pay" className="text-xl">
            Pay this invoice
          </h2>
          <p className="text-sm text-muted">
            You can also pay into your business transfer account (see Payments)
            or send a cheque; finance records those.
          </p>
          <PayInvoiceForm
            businessId={id}
            number={inv.number}
            balanceNaira={inv.balanceKobo / 100}
            idempotencyKey={key}
          />
        </section>
      ) : null}
    </AccountShell>
  );
}
