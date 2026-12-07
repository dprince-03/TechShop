import Link from "next/link";
import { connection } from "next/server";

import { Status, Table } from "@techshop/ui/components";

import { PageHead } from "@/components/PageHead";
import { Tabs } from "@/components/Tabs";
import { shifts } from "@/features/pos/server";
import { requireStaff } from "@/features/session/server";
import { formatDateTime, formatKobo, param } from "@/lib/format";

export const metadata = { title: "Shifts | TechShop Staff" };

const TABS = [
  { key: "open", label: "Open" },
  { key: "closed", label: "Closed" },
] as const;

export default async function ShiftsPage(props: PageProps<"/pos/shifts">) {
  await connection();
  await requireStaff("pos.close_shift");
  const sp = await props.searchParams;
  const status = param(sp.status) === "closed" ? "closed" : "open";
  const rows = await shifts(status);
  return (
    <div className="stack stack--lg">
      <PageHead
        title="Shifts"
        description="Open shifts to count and close, and the cash differences found at close."
        actions={
          <Link className="btn btn--ghost btn--sm" href="/pos">
            Back to the till
          </Link>
        }
      />
      <Tabs
        label="Shift status"
        current={status}
        items={TABS.map((t) => ({ ...t, href: `/pos/shifts?status=${t.key}` }))}
      />
      <Table
        caption={
          status === "open" ? "Open shifts" : "Closed shifts, newest first"
        }
        rows={rows}
        rowKey={(s) => s.id}
        href={(s) => `/pos/shifts/${s.id}`}
        empty={{
          title: status === "open" ? "No open shifts" : "No closed shifts",
          body:
            status === "open"
              ? "Shifts appear here while a cashier is on a till."
              : "Closed shifts and their cash counts appear here.",
        }}
        columns={[
          { label: "Store", cell: (s) => s.storeName },
          { label: "Till", cell: (s) => s.tillLabel },
          { label: "Cashier", cell: (s) => s.cashierName },
          { label: "Opened", cell: (s) => formatDateTime(s.openedAt) },
          { label: "Sales", numeric: true, cell: (s) => s.sales },
          {
            label: "Takings",
            numeric: true,
            cell: (s) => formatKobo(s.totalKobo),
          },
          ...(status === "closed"
            ? [
                {
                  label: "Drawer",
                  cell: (s: (typeof rows)[number]) => (
                    <VarianceStatus kobo={s.varianceKobo ?? 0} />
                  ),
                },
              ]
            : []),
        ]}
      />
    </div>
  );
}

function VarianceStatus({ kobo }: { kobo: number }) {
  if (kobo === 0) return <Status label="Balanced" tone="success" />;
  return kobo < 0 ? (
    <Status label={`Short ${formatKobo(-kobo)}`} tone="danger" />
  ) : (
    <Status label={`Over ${formatKobo(kobo)}`} tone="warning" />
  );
}
