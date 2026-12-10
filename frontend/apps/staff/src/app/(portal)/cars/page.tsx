import Link from "next/link";
import { connection } from "next/server";

import { Status, Table, humanise } from "@techshop/ui/components";

import { PageHead } from "@/components/PageHead";
import { Tabs } from "@/components/Tabs";
import {
  FinancingControls,
  ViewingControls,
} from "@/features/cars/components/Controls";
import {
  INCOME,
  SLOTS,
  carStatusTone,
  financingTone,
  viewingTone,
} from "@/features/cars/labels";
import { listCars, listFinancing, listViewings } from "@/features/cars/server";
import { can, requireStaff } from "@/features/session/server";
import { formatDate, formatDateTime, formatKobo, param } from "@/lib/format";

export const metadata = { title: "Car sales | TechShop Staff" };

const TABS = [
  { key: "listings", label: "Listings" },
  { key: "viewings", label: "Viewings" },
  { key: "financing", label: "Financing" },
];

const FILTERS: Record<string, [string, string][]> = {
  listings: [
    ["", "All"],
    ["draft", "Drafts"],
    ["active", "On sale"],
    ["reserved", "Reserved"],
    ["sold", "Sold"],
    ["withdrawn", "Withdrawn"],
  ],
  viewings: [
    ["requested", "To confirm"],
    ["confirmed", "Confirmed"],
    ["completed", "Seen"],
    ["no_show", "No-show"],
    ["cancelled", "Cancelled"],
    ["", "All"],
  ],
  financing: [
    ["new", "New"],
    ["contacted", "Contacted"],
    ["referred", "Referred"],
    ["closed", "Closed"],
    ["", "All"],
  ],
};

export default async function CarsPage(props: PageProps<"/cars">) {
  await connection();
  const sp = await props.searchParams;
  const tab = TABS.some((t) => t.key === param(sp.tab))
    ? param(sp.tab)!
    : "listings";
  const me = await requireStaff("cars.view");
  const manage = can(me, "cars.manage");
  const status = param(sp.status) ?? FILTERS[tab][0][0];
  return (
    <div className="stack stack--lg">
      <PageHead
        title="Car sales"
        description="Cars for sale: listings, papers, inspections, viewings and financing enquiries."
        actions={
          manage ? (
            <Link className="btn btn--inverse btn--sm" href="/cars/new">
              New listing
            </Link>
          ) : null
        }
      />
      <Tabs
        label="Car sales sections"
        current={tab}
        items={TABS.map((t) => ({ ...t, href: `/cars?tab=${t.key}` }))}
      />
      <nav aria-label="Filter" className="cluster">
        {FILTERS[tab].map(([key, label]) => (
          <Link
            key={key || "all"}
            href={`/cars?tab=${tab}&status=${key}`}
            className={`btn btn--sm ${status === key ? "btn--inverse" : "btn--ghost"}`}
            aria-current={status === key ? "true" : undefined}
          >
            {label}
          </Link>
        ))}
      </nav>
      {tab === "listings" ? (
        <Listings status={status} q={param(sp.q)} />
      ) : tab === "viewings" ? (
        <Viewings status={status} manage={manage} />
      ) : (
        <Financing status={status} manage={manage} />
      )}
    </div>
  );
}

async function Listings({ status, q }: { status: string; q?: string }) {
  const rows = await listCars(status || undefined, q);
  return (
    <section className="stack" aria-label="Listings">
      <form method="get" action="/cars" className="cluster" role="search">
        <input type="hidden" name="tab" value="listings" />
        <input type="hidden" name="status" value={status} />
        <input
          name="q"
          className="input"
          aria-label="Search by make, model, reference or VIN"
          placeholder="Make, model, reference or VIN"
          defaultValue={q ?? ""}
          maxLength={60}
          style={{ maxWidth: "20rem" }}
        />
        <button className="btn btn--secondary btn--sm">Search</button>
      </form>
      <Table
        caption="Car listings, newest first"
        rows={rows}
        rowKey={(c) => c.id}
        href={(c) => `/cars/${c.id}`}
        empty={{ title: "No cars here", body: "List one with “New listing”." }}
        columns={[
          { label: "Ref", cell: (c) => c.reference },
          { label: "Car", cell: (c) => c.title },
          { label: "Seller", cell: (c) => c.sellerName },
          { label: "Location", cell: (c) => c.location },
          {
            label: "Status",
            cell: (c) => (
              <Status
                label={humanise(c.status)}
                tone={carStatusTone(c.status)}
              />
            ),
          },
          { label: "Photos", numeric: true, cell: (c) => c.photos },
          {
            label: "Open viewings",
            numeric: true,
            cell: (c) => c.openViewings,
          },
          {
            label: "Price",
            numeric: true,
            cell: (c) => formatKobo(c.priceKobo),
          },
          { label: "Listed", cell: (c) => formatDate(c.createdAt) },
        ]}
      />
    </section>
  );
}

async function Viewings({
  status,
  manage,
}: {
  status: string;
  manage: boolean;
}) {
  const rows = await listViewings(status || undefined);
  return (
    <Table
      caption="Viewing requests, soonest first"
      rows={rows}
      rowKey={(v) => v.id}
      empty={{
        title: "No viewings",
        body: "Requests from the car pages appear here.",
      }}
      columns={[
        { label: "Ref", cell: (v) => v.reference },
        {
          label: "Car",
          cell: (v) => (
            <Link className="link" href={`/cars/${v.carId}`}>
              {v.carTitle}
            </Link>
          ),
        },
        {
          label: "When",
          cell: (v) => `${formatDate(v.date)}, ${SLOTS[v.slot] ?? v.slot}`,
        },
        { label: "Customer", cell: (v) => `${v.name} · ${v.phone}` },
        { label: "Their note", cell: (v) => v.notes ?? "—" },
        {
          label: "Status",
          cell: (v) => (
            <Status label={humanise(v.status)} tone={viewingTone(v.status)} />
          ),
        },
        ...(manage
          ? [
              {
                label: "Update",
                cell: (v: (typeof rows)[number]) => (
                  <ViewingControls id={v.id} status={v.status} />
                ),
              },
            ]
          : []),
      ]}
    />
  );
}

async function Financing({
  status,
  manage,
}: {
  status: string;
  manage: boolean;
}) {
  const rows = await listFinancing(status || undefined);
  return (
    <section className="stack" aria-label="Financing">
      <p className="text-sm text-muted">
        Refer an enquiry to a finance partner only when the customer agreed to
        share their details.
      </p>
      <Table
        caption="Financing enquiries, newest first"
        rows={rows}
        rowKey={(f) => f.id}
        empty={{
          title: "No enquiries",
          body: "Enquiries from the car pages appear here.",
        }}
        columns={[
          {
            label: "Car",
            cell: (f) => (
              <Link className="link" href={`/cars/${f.carId}`}>
                {f.carTitle}
              </Link>
            ),
          },
          {
            label: "Customer",
            cell: (f) => [f.name, f.phone, f.email].filter(Boolean).join(" · "),
          },
          {
            label: "Income",
            cell: (f) => (f.incomeBand ? INCOME[f.incomeBand] : "—"),
          },
          {
            label: "Down payment",
            numeric: true,
            cell: (f) =>
              f.downPaymentKobo ? formatKobo(f.downPaymentKobo) : "—",
          },
          { label: "May share", cell: (f) => (f.shareConsent ? "Yes" : "No") },
          { label: "Received", cell: (f) => formatDateTime(f.createdAt) },
          {
            label: "Status",
            cell: (f) => (
              <Status
                label={humanise(f.status)}
                tone={financingTone(f.status)}
              />
            ),
          },
          ...(manage
            ? [
                {
                  label: "Update",
                  cell: (f: (typeof rows)[number]) => (
                    <FinancingControls
                      id={f.id}
                      status={f.status}
                      consent={f.shareConsent}
                    />
                  ),
                },
              ]
            : []),
        ]}
      />
    </section>
  );
}
