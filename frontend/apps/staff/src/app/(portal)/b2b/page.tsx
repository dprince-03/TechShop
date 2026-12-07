import Link from "next/link";
import { connection } from "next/server";

import { Status, Table, humanise } from "@techshop/ui/components";

import { Figures } from "@/components/Figures";
import { PageHead } from "@/components/PageHead";
import { Tabs } from "@/components/Tabs";
import { statusTone } from "@/features/b2b/status";
import {
  listBusinesses,
  listCredit,
  listQuotes,
  receivables,
} from "@/features/b2b/server";
import { requireStaff } from "@/features/session/server";
import { formatDate, formatDateTime, formatKobo, param } from "@/lib/format";

export const metadata = { title: "B2B | TechShop Staff" };

const TABS = [
  { key: "businesses", label: "Businesses" },
  { key: "quotes", label: "Quotes" },
  { key: "credit", label: "Credit" },
  { key: "receivables", label: "Receivables" },
];

export default async function B2bPage(props: PageProps<"/b2b">) {
  await connection();
  const sp = await props.searchParams;
  const tab = TABS.some((t) => t.key === param(sp.tab))
    ? param(sp.tab)!
    : "businesses";
  await requireStaff("business.view");
  return (
    <div className="stack stack--lg">
      <PageHead
        title="B2B"
        description="Business accounts, quotes, credit lines and what businesses owe."
      />
      <Tabs
        label="B2B sections"
        current={tab}
        items={TABS.map((t) => ({ ...t, href: `/b2b?tab=${t.key}` }))}
      />
      {tab === "businesses" ? (
        <Businesses status={param(sp.status)} q={param(sp.q)} />
      ) : null}
      {tab === "quotes" ? (
        <Quotes status={param(sp.status)} mine={param(sp.mine) === "1"} />
      ) : null}
      {tab === "credit" ? <Credit status={param(sp.status)} /> : null}
      {tab === "receivables" ? <Receivables /> : null}
    </div>
  );
}

function Filters({
  tab,
  options,
  current,
}: {
  tab: string;
  options: [string, string][];
  current: string;
}) {
  return (
    <nav aria-label="Filter" className="cluster">
      {options.map(([key, label]) => (
        <Link
          key={key}
          href={`/b2b?tab=${tab}&status=${key}`}
          className={`btn btn--sm ${current === key ? "btn--inverse" : "btn--ghost"}`}
          aria-current={current === key ? "true" : undefined}
        >
          {label}
        </Link>
      ))}
    </nav>
  );
}

async function Businesses({ status, q }: { status?: string; q?: string }) {
  const rows = await listBusinesses(status, q);
  return (
    <section className="stack" aria-label="Businesses">
      <form className="cluster" action="/b2b" role="search">
        <input type="hidden" name="tab" value="businesses" />
        <label className="field">
          <span className="field__label">Search</span>
          <input
            name="q"
            className="input"
            defaultValue={q}
            placeholder="Name or RC number"
          />
        </label>
        <label className="field">
          <span className="field__label">Status</span>
          <select name="status" className="input" defaultValue={status ?? ""}>
            <option value="">All</option>
            <option value="pending_verification">Waiting verification</option>
            <option value="active">Active</option>
            <option value="suspended">Suspended</option>
            <option value="rejected">Rejected</option>
          </select>
        </label>
        <button className="btn btn--secondary btn--sm">Show</button>
      </form>
      <Table
        caption="Business accounts"
        rows={rows}
        rowKey={(b) => b.id}
        href={(b) => `/b2b/businesses/${b.id}`}
        empty={{
          title: "No businesses",
          body: "Businesses appear here when they register on the wholesale site.",
        }}
        columns={[
          { label: "Business", cell: (b) => b.legalName },
          { label: "RC number", cell: (b) => b.rcNumber ?? "—" },
          {
            label: "Status",
            cell: (b) => (
              <Status label={humanise(b.status)} tone={statusTone(b.status)} />
            ),
          },
          {
            label: "Credit",
            cell: (b) => (b.creditStatus ? humanise(b.creditStatus) : "None"),
          },
          {
            label: "Limit",
            numeric: true,
            cell: (b) =>
              b.creditLimitKobo ? formatKobo(b.creditLimitKobo) : "—",
          },
          { label: "Members", numeric: true, cell: (b) => b.members },
          { label: "Manager", cell: (b) => b.accountManager ?? "—" },
          { label: "Registered", cell: (b) => formatDate(b.createdAt) },
        ]}
      />
    </section>
  );
}

async function Quotes({ status, mine }: { status?: string; mine: boolean }) {
  const rows = await listQuotes(status, mine);
  const current = status ?? "open";
  return (
    <section className="stack" aria-label="Quotes">
      <div className="cluster cluster--between">
        <Filters
          tab="quotes"
          current={current}
          options={[
            ["open", "To work on"],
            ["sent", "Sent"],
            ["accepted", "Accepted"],
            ["declined", "Declined"],
            ["expired", "Expired"],
          ]}
        />
        <Link
          className="link text-sm"
          href={`/b2b?tab=quotes&status=${current}${mine ? "" : "&mine=1"}`}
        >
          {mine ? "Show everyone’s" : "Show only mine"}
        </Link>
      </div>
      <Table
        caption="Quotes"
        rows={rows}
        rowKey={(q) => q.number}
        href={(q) => `/b2b/quotes/${q.number}`}
        empty={{
          title: "No quotes here",
          body: "New requests from the wholesale site land in “To work on”.",
        }}
        columns={[
          { label: "Quote", cell: (q) => q.number },
          {
            label: "Customer",
            cell: (q) => q.businessName ?? q.requester ?? "—",
          },
          {
            label: "Status",
            cell: (q) => (
              <Status label={humanise(q.status)} tone={statusTone(q.status)} />
            ),
          },
          { label: "Lines", numeric: true, cell: (q) => q.lines },
          {
            label: "Total",
            numeric: true,
            cell: (q) => (q.totalKobo ? formatKobo(q.totalKobo) : "—"),
          },
          { label: "Taken by", cell: (q) => q.assignedTo ?? "Nobody" },
          { label: "Requested", cell: (q) => formatDateTime(q.createdAt) },
        ]}
      />
    </section>
  );
}

async function Credit({ status }: { status?: string }) {
  const rows = await listCredit(status);
  return (
    <section className="stack" aria-label="Credit lines">
      <Filters
        tab="credit"
        current={status ?? "waiting"}
        options={[
          ["waiting", "Needs a decision"],
          ["approved", "Approved"],
          ["on_hold", "On hold"],
          ["suspended", "Suspended"],
          ["declined", "Declined"],
          ["closed", "Closed"],
        ]}
      />
      <Table
        caption="Credit lines"
        rows={rows}
        rowKey={(c) => c.businessId}
        href={(c) => `/b2b/businesses/${c.businessId}`}
        empty={{
          title: "Nothing here",
          body: "Applications and proposals waiting for a decision show up first.",
        }}
        columns={[
          { label: "Business", cell: (c) => c.businessName },
          {
            label: "Status",
            cell: (c) => (
              <Status label={humanise(c.status)} tone={statusTone(c.status)} />
            ),
          },
          {
            label: "Asked for",
            numeric: true,
            cell: (c) =>
              c.requestedLimitKobo ? formatKobo(c.requestedLimitKobo) : "—",
          },
          {
            label: "Proposed",
            numeric: true,
            cell: (c) =>
              c.proposedLimitKobo
                ? `${formatKobo(c.proposedLimitKobo)} / ${c.proposedTermDays} days`
                : "—",
          },
          {
            label: "Limit",
            numeric: true,
            cell: (c) =>
              c.limitKobo
                ? `${formatKobo(c.limitKobo)} / ${c.termDays} days`
                : "—",
          },
          {
            label: "Used",
            numeric: true,
            cell: (c) => formatKobo(c.usedKobo ?? 0),
          },
        ]}
      />
    </section>
  );
}

async function Receivables() {
  const { invoices, ageing } = await receivables();
  const sum = (
    k: "currentKobo" | "days1To30Kobo" | "days31To60Kobo" | "daysOver60Kobo",
  ) => ageing.reduce((t, a) => t + (a[k] ?? 0), 0);
  return (
    <>
      <Figures
        items={[
          { label: "Not yet due", value: formatKobo(sum("currentKobo")) },
          { label: "1–30 days late", value: formatKobo(sum("days1To30Kobo")) },
          {
            label: "31–60 days late",
            value: formatKobo(sum("days31To60Kobo")),
          },
          {
            label: "Over 60 days late",
            value: formatKobo(sum("daysOver60Kobo")),
          },
        ]}
      />
      <section className="stack" aria-label="Open invoices">
        <Table
          caption="Open invoices, overdue first"
          rows={invoices}
          rowKey={(i) => i.number}
          href={(i) => `/b2b/invoices/${i.number}`}
          empty={{
            title: "Nothing owed",
            body: "Invoices for orders on account appear here until they are paid.",
          }}
          columns={[
            { label: "Invoice", cell: (i) => i.number },
            { label: "Business", cell: (i) => i.businessName ?? "—" },
            {
              label: "Status",
              cell: (i) => (
                <Status
                  label={humanise(i.status)}
                  tone={statusTone(i.status)}
                />
              ),
            },
            { label: "Due", cell: (i) => formatDate(i.dueAt) },
            {
              label: "Days late",
              numeric: true,
              cell: (i) => (i.daysOverdue ? i.daysOverdue : "—"),
            },
            {
              label: "Total",
              numeric: true,
              cell: (i) => formatKobo(i.totalKobo),
            },
            {
              label: "Still owed",
              numeric: true,
              cell: (i) => formatKobo(i.balanceKobo),
            },
          ]}
        />
      </section>
      <section className="stack" aria-label="Ageing by business">
        <Table
          caption="Ageing by business"
          rows={ageing}
          rowKey={(a) => a.businessId}
          href={(a) => `/b2b/businesses/${a.businessId}`}
          columns={[
            { label: "Business", cell: (a) => a.businessName },
            {
              label: "Not yet due",
              numeric: true,
              cell: (a) => formatKobo(a.currentKobo),
            },
            {
              label: "1–30",
              numeric: true,
              cell: (a) => formatKobo(a.days1To30Kobo),
            },
            {
              label: "31–60",
              numeric: true,
              cell: (a) => formatKobo(a.days31To60Kobo),
            },
            {
              label: "Over 60",
              numeric: true,
              cell: (a) => formatKobo(a.daysOver60Kobo),
            },
            {
              label: "Total",
              numeric: true,
              cell: (a) => formatKobo(a.outstandingKobo),
            },
          ]}
        />
      </section>
    </>
  );
}
