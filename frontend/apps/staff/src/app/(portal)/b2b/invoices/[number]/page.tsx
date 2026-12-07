import Link from "next/link";
import { notFound } from "next/navigation";
import { connection } from "next/server";

import { ApiError } from "@techshop/api-client";
import { Status, Table, humanise } from "@techshop/ui/components";

import { Details } from "@/components/Details";
import { PageHead } from "@/components/PageHead";
import { invoiceDetail } from "@/features/b2b/server";
import { statusTone } from "@/features/b2b/status";
import { requireStaff } from "@/features/session/server";
import { formatDate, formatKobo } from "@/lib/format";

export const metadata = { title: "Invoice | TechShop Staff" };

export default async function InvoicePage(
  props: PageProps<"/b2b/invoices/[number]">,
) {
  await connection();
  await requireStaff("business.view");
  const { number } = await props.params;
  const inv = await invoiceDetail(number).catch((e) => {
    if (e instanceof ApiError && (e.status === 404 || e.status === 422))
      notFound();
    throw e;
  });
  return (
    <div className="stack stack--lg">
      <PageHead
        title={`Invoice ${inv.number}`}
        description={
          <>
            <Status
              label={humanise(inv.status)}
              tone={statusTone(inv.status)}
            />{" "}
            · {humanise(inv.kind)} invoice · issued {formatDate(inv.issuedAt)}
          </>
        }
        actions={
          <a
            className="btn btn--secondary btn--sm"
            href={`/b2b/invoices/${inv.number}/pdf`}
            target="_blank"
            rel="noopener"
          >
            Open PDF
          </a>
        }
      />
      <section className="card stack" aria-label="Summary">
        <Details
          items={[
            [
              "Business",
              <Link
                key="b"
                className="link"
                href={`/b2b/businesses/${inv.businessId}`}
              >
                {inv.businessName}
              </Link>,
            ],
            ["Order", inv.orderNumber],
            ["Due", formatDate(inv.dueAt)],
            [
              "Days late",
              inv.daysOverdue ? String(inv.daysOverdue) : undefined,
            ],
            ["Subtotal", formatKobo(inv.subtotalKobo)],
            ["VAT", formatKobo(inv.vatKobo)],
            [
              "Delivery",
              inv.deliveryFeeKobo ? formatKobo(inv.deliveryFeeKobo) : undefined,
            ],
            ["Total", formatKobo(inv.totalKobo)],
            ["Paid", formatKobo(inv.paidKobo)],
            [
              "Still owed",
              <strong key="o" className="tabular-nums">
                {formatKobo(inv.balanceKobo)}
              </strong>,
            ],
            ["IRN", inv.irn],
          ]}
        />
      </section>
      <Table
        caption="Invoice lines"
        rows={inv.lines ?? []}
        rowKey={(l) => `${l.sku}-${l.description}`}
        columns={[
          { label: "Item", cell: (l) => l.description },
          { label: "SKU", cell: (l) => l.sku ?? "—" },
          { label: "Quantity", numeric: true, cell: (l) => l.quantity },
          {
            label: "Unit price",
            numeric: true,
            cell: (l) => formatKobo(l.unitPriceKobo),
          },
          { label: "VAT", numeric: true, cell: (l) => formatKobo(l.vatKobo) },
          {
            label: "Line total",
            numeric: true,
            cell: (l) => formatKobo(l.lineTotalKobo),
          },
        ]}
      />
    </div>
  );
}
