import Link from "next/link";
import { notFound } from "next/navigation";
import { connection } from "next/server";

import { ApiError } from "@techshop/api-client";
import { Status, Table, humanise } from "@techshop/ui/components";

import { Details } from "@/components/Details";
import { PageHead } from "@/components/PageHead";
import {
  PricingForm,
  QuoteActions,
} from "@/features/b2b/components/QuoteControls";
import { quoteDetail } from "@/features/b2b/server";
import { statusTone } from "@/features/b2b/status";
import { can, requireStaff } from "@/features/session/server";
import { formatDate, formatDateTime, formatKobo } from "@/lib/format";

export const metadata = { title: "Quote | TechShop Staff" };

/** A Lagos calendar date (YYYY-MM-DD) `days` from now: today, or a default quote expiry. */
const lagosDateIn = (days: number) =>
  new Intl.DateTimeFormat("en-CA", { timeZone: "Africa/Lagos" }).format(
    new Date(Date.now() + days * 86_400_000),
  );

export default async function QuotePage(
  props: PageProps<"/b2b/quotes/[number]">,
) {
  await connection();
  const me = await requireStaff("business.view");
  const { number } = await props.params;
  const q = await quoteDetail(number).catch((e) => {
    if (e instanceof ApiError && (e.status === 404 || e.status === 422))
      notFound();
    throw e;
  });
  const open = q.status === "requested" || q.status === "drafting";
  const lines = q.lines ?? [];
  return (
    <div className="stack stack--lg">
      <PageHead
        title={`Quote ${q.number}`}
        description={
          <>
            <Status label={humanise(q.status)} tone={statusTone(q.status)} /> ·{" "}
            {q.businessName ?? q.companyName ?? q.contactName} · requested{" "}
            {formatDateTime(q.createdAt)}
          </>
        }
      />
      <div className="grid" style={{ ["--grid-min" as string]: "22rem" }}>
        <section className="card stack" aria-labelledby="req-title">
          <h2 id="req-title" className="text-xl">
            Request
          </h2>
          <Details
            items={[
              [
                "Business",
                q.businessId ? (
                  <Link
                    className="link"
                    href={`/b2b/businesses/${q.businessId}`}
                  >
                    {q.businessName}
                  </Link>
                ) : undefined,
              ],
              [
                "Company (not registered)",
                q.businessId ? undefined : q.companyName,
              ],
              [
                "Contact",
                [q.contactName, q.contactPhone, q.contactEmail]
                  .filter(Boolean)
                  .join(" · "),
              ],
              ["Deliver to", q.deliveryState],
              ["Needed by", q.neededBy ? formatDate(q.neededBy) : undefined],
              ["VAT invoice", q.needsVatInvoice ? "Yes" : "No"],
              ["Wants credit", q.wantsCredit ? "Yes" : "No"],
              ["Their notes", q.notes],
              ["Taken by", q.assignedTo ?? "Nobody"],
            ]}
          />
        </section>
        <section className="card stack" aria-labelledby="sum-title">
          <h2 id="sum-title" className="text-xl">
            Quote
          </h2>
          <Details
            items={[
              ["Items", q.itemsKobo ? formatKobo(q.itemsKobo) : undefined],
              [
                "Delivery",
                q.deliveryFeeKobo !== undefined && q.totalKobo
                  ? formatKobo(q.deliveryFeeKobo)
                  : undefined,
              ],
              ["VAT included", q.vatKobo ? formatKobo(q.vatKobo) : undefined],
              [
                "Total",
                q.totalKobo ? (
                  <strong className="tabular-nums">
                    {formatKobo(q.totalKobo)}
                  </strong>
                ) : (
                  "Not priced yet"
                ),
              ],
              [
                "Valid until",
                q.validUntil ? formatDate(q.validUntil) : undefined,
              ],
              ["Sent", q.sentAt ? formatDateTime(q.sentAt) : undefined],
              ["Order", q.orderNumber],
              ["Why declined or closed", q.declineReason],
            ]}
          />
          {can(me, "business.quotes") ? (
            <QuoteActions
              number={q.number}
              status={q.status}
              assigned={Boolean(q.assignedTo)}
              priced={q.status === "drafting" && Boolean(q.totalKobo)}
            />
          ) : null}
        </section>
      </div>

      {open && can(me, "business.quotes") ? (
        <section className="stack" aria-labelledby="price-title">
          <h2 id="price-title" className="text-2xl">
            Pricing
          </h2>
          <PricingForm
            number={q.number}
            minDate={lagosDateIn(0)}
            deliveryFeeKobo={q.deliveryFeeKobo}
            validUntil={q.validUntil ?? lagosDateIn(7)}
            staffNote={q.staffNote}
            lines={lines.map((l) => ({
              listingId: l.listingId,
              description: l.description,
              name: l.productName
                ? `${l.productName}${l.variantName ? ` ${l.variantName}` : ""}`
                : (l.description ?? "Requested item"),
              sku: l.sku,
              quantity: l.quantity,
              available: l.available,
              listPriceKobo: l.listPriceKobo,
              unitPriceKobo: l.unitPriceKobo,
              quotable: l.quotable,
            }))}
          />
        </section>
      ) : (
        <section className="stack" aria-labelledby="lines-title">
          <h2 id="lines-title" className="text-2xl">
            Lines
          </h2>
          <Table
            caption="Quoted lines"
            rows={lines}
            rowKey={(l) => l.id}
            columns={[
              {
                label: "Item",
                cell: (l) =>
                  l.productName
                    ? `${l.productName} ${l.variantName ?? ""}`
                    : l.description,
              },
              { label: "SKU", cell: (l) => l.sku ?? "—" },
              { label: "Quantity", numeric: true, cell: (l) => l.quantity },
              {
                label: "Unit price",
                numeric: true,
                cell: (l) =>
                  l.unitPriceKobo ? formatKobo(l.unitPriceKobo) : "—",
              },
              {
                label: "Line total",
                numeric: true,
                cell: (l) =>
                  l.lineTotalKobo ? formatKobo(l.lineTotalKobo) : "—",
              },
            ]}
          />
        </section>
      )}
    </div>
  );
}
