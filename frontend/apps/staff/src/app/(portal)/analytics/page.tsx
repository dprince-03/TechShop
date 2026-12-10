import { connection } from "next/server";

import { ApiError } from "@techshop/api-client";
import { Table, humanise } from "@techshop/ui/components";

import { Figures } from "@/components/Figures";
import { PageHead } from "@/components/PageHead";
import styles from "@/features/analytics/Analytics.module.css";
import { SalesChart } from "@/features/analytics/SalesChart";
import { requireStaff } from "@/features/session/server";
import { bff } from "@/lib/bff";
import { formatKobo, param } from "@/lib/format";

export const metadata = { title: "Analytics | TechShop Staff" };

const DATE = /^\d{4}-\d{2}-\d{2}$/;
const CHANNEL: Record<string, string> = {
  market: "Market website",
  app: "Customer app",
  wholesale: "Wholesale",
  pos: "Stores (POS)",
};
const STEP: Record<string, string> = {
  product_view: "Viewed a product",
  add_to_cart: "Added to cart",
  begin_checkout: "Started checkout",
  purchase: "Bought",
};
const CONDITION: Record<string, string> = {
  new: "New",
  uk_used: "UK used",
  refurbished: "Refurbished",
  open_box: "Open box",
};
const pct = (r: number) => `${Math.round(r * 1000) / 10}%`;

export default async function AnalyticsPage(props: PageProps<"/analytics">) {
  await connection();
  await requireStaff("analytics.view");
  const sp = await props.searchParams;
  const from = param(sp.from);
  const to = param(sp.to);
  let report;
  let problem = "";
  try {
    report = await (
      await bff.api()
    ).get("/api/v1/staff/analytics", {
      query: {
        from: from && DATE.test(from) ? from : undefined,
        to: to && DATE.test(to) ? to : undefined,
      },
      init: { cache: "no-store" },
    });
  } catch (e) {
    if (!(e instanceof ApiError) || e.status !== 422) throw e;
    problem = e.detail || "Check the dates.";
    report = await (
      await bff.api()
    ).get("/api/v1/staff/analytics", { init: { cache: "no-store" } });
  }
  const t = report.totals;
  const days = report.days ?? [];
  const funnel = report.funnel ?? [];
  const tracked = funnel.some((s) => s.visitors > 0);

  return (
    <div className="stack stack--lg">
      <PageHead
        title="Analytics"
        description="Sales, best sellers, stock cover and the shopping funnel. Figures are totals only; no customer details."
      />
      <form
        method="get"
        action="/analytics"
        className="cluster"
        aria-label="Date range"
      >
        <label className="field">
          <span className="field__label">From</span>
          <input
            type="date"
            name="from"
            className="input"
            defaultValue={report.from}
          />
        </label>
        <label className="field">
          <span className="field__label">To</span>
          <input
            type="date"
            name="to"
            className="input"
            defaultValue={report.to}
          />
        </label>
        <button
          className="btn btn--secondary btn--sm"
          style={{ alignSelf: "end" }}
        >
          Show
        </button>
      </form>
      {problem ? (
        <p className="alert alert--error" role="alert">
          {problem} Showing the last 30 days instead.
        </p>
      ) : null}

      <Figures
        items={[
          {
            label: "Sales",
            value: formatKobo(t.salesKobo),
            note: `${report.from} to ${report.to}`,
          },
          { label: "Orders", value: t.orders.toLocaleString("en-NG") },
          {
            label: "Average order",
            value: t.orders ? formatKobo(t.averageOrderKobo) : "—",
          },
          {
            label: "Refunded",
            value: formatKobo(t.refundedKobo),
            note: `${t.refunds} refund${t.refunds === 1 ? "" : "s"}, not taken off sales`,
          },
        ]}
      />

      <section className="card card--roomy stack" aria-labelledby="daily-title">
        <h2 id="daily-title" className="text-xl">
          Sales by day
        </h2>
        <p className="text-sm text-muted">
          Paid and in-progress orders, by the day they were placed (Lagos time).
          Unpaid and cancelled orders are left out.
        </p>
        <SalesChart days={days} />
      </section>

      <div className="grid" style={{ ["--grid-min" as string]: "24rem" }}>
        <section className="stack" aria-labelledby="channels-title">
          <h2 id="channels-title" className="text-xl">
            By channel
          </h2>
          <Table
            caption="Sales by channel"
            rows={report.channels ?? []}
            rowKey={(c) => c.channel}
            columns={[
              {
                label: "Channel",
                cell: (c) => CHANNEL[c.channel] ?? humanise(c.channel),
              },
              { label: "Orders", numeric: true, cell: (c) => c.orders },
              {
                label: "Sales",
                numeric: true,
                cell: (c) => formatKobo(c.salesKobo),
              },
              {
                label: "Share",
                numeric: true,
                cell: (c) =>
                  t.salesKobo ? pct(c.salesKobo / t.salesKobo) : "—",
              },
            ]}
          />
        </section>
        <section className="card stack" aria-labelledby="funnel-title">
          <h2 id="funnel-title" className="text-xl">
            Shopping funnel
          </h2>
          {tracked ? (
            <ol className={styles.funnel}>
              {funnel.map((s) => (
                <li key={s.step} className={styles.step}>
                  <span className="cluster cluster--between text-sm">
                    <span>{STEP[s.step] ?? humanise(s.step)}</span>
                    <span className="tabular-nums">
                      {s.visitors.toLocaleString("en-NG")}
                      {s.step !== "product_view"
                        ? ` (${pct(s.rate)} of previous)`
                        : ""}
                    </span>
                  </span>
                  <span className={styles.track} aria-hidden="true">
                    <span
                      className={styles.fill}
                      style={{
                        width: `${(s.visitors / Math.max(1, funnel[0].visitors)) * 100}%`,
                      }}
                    />
                  </span>
                </li>
              ))}
            </ol>
          ) : (
            <p className="text-sm text-muted">
              No tracked visits in this range yet.
            </p>
          )}
          <p className="text-xs text-muted">
            Counts visitors who agreed to tracking, so the real numbers are
            higher.
          </p>
        </section>
      </div>

      <section className="stack" aria-labelledby="top-title">
        <h2 id="top-title" className="text-xl">
          Top products
        </h2>
        <Table
          caption="Top 10 products by sales"
          rows={report.topProducts ?? []}
          rowKey={(p) => p.variantId}
          empty={{
            title: "No sales in this range",
            body: "Pick a wider range.",
          }}
          columns={[
            {
              label: "Product",
              cell: (p) => `${p.productName} · ${p.variantName}`,
            },
            { label: "SKU", cell: (p) => p.sku },
            { label: "Units", numeric: true, cell: (p) => p.units },
            { label: "Orders", numeric: true, cell: (p) => p.orders },
            {
              label: "Sales",
              numeric: true,
              cell: (p) => formatKobo(p.salesKobo),
            },
          ]}
        />
      </section>

      <section className="stack" aria-labelledby="cover-title">
        <h2 id="cover-title" className="text-xl">
          Stock cover
        </h2>
        <p className="text-sm text-muted">
          How many days the stock in our warehouses lasts at the last 30 days’
          selling rate. Lowest first; only items that sold in the last 30 days.
        </p>
        <Table
          caption="Stock cover, lowest first"
          rows={report.stockCover ?? []}
          rowKey={(c) => `${c.variantId}-${c.condition}`}
          empty={{
            title: "Nothing sold in the last 30 days",
            body: "Cover needs recent sales.",
          }}
          columns={[
            {
              label: "Product",
              cell: (c) => `${c.productName} · ${c.variantName}`,
            },
            {
              label: "Condition",
              cell: (c) => CONDITION[c.condition] ?? c.condition,
            },
            { label: "Sold (30 days)", numeric: true, cell: (c) => c.sold30d },
            { label: "Available", numeric: true, cell: (c) => c.available },
            {
              label: "Cover",
              numeric: true,
              cell: (c) =>
                c.available > 0 ? `${c.coverDays} days` : "Out of stock",
            },
          ]}
        />
      </section>
    </div>
  );
}
