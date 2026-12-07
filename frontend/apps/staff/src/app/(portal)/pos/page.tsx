import Link from "next/link";
import { connection } from "next/server";

import { Table } from "@techshop/ui/components";

import { PageHead } from "@/components/PageHead";
import { OpenShiftForm } from "@/features/pos/components/ShiftForms";
import { Till } from "@/features/pos/components/Till";
import { currentShift, tills } from "@/features/pos/server";
import { can, requireStaff } from "@/features/session/server";
import { formatDateTime, formatKobo } from "@/lib/format";

export const metadata = { title: "Point of sale | TechShop Staff" };

export default async function PosPage() {
  await connection();
  const me = await requireStaff("pos.sell");
  const manager = can(me, "pos.close_shift");
  const shift = await currentShift();
  const managerLinks = manager ? (
    <>
      <Link className="btn btn--ghost btn--sm" href="/pos/shifts">
        Shifts
      </Link>
      <Link className="btn btn--ghost btn--sm" href="/pos/tills">
        Tills
      </Link>
    </>
  ) : null;

  if (!shift) {
    const all = await tills();
    const free = all.filter((t) => t.status === "active" && !t.shiftId);
    return (
      <div className="stack stack--lg">
        <PageHead
          title="Point of sale"
          description="Open a shift on a till to start selling."
          actions={managerLinks}
        />
        {free.length === 0 ? (
          <p className="alert alert--warning">
            Every till is in use or retired.
            {manager
              ? " Add a till, or close a shift that has ended."
              : " Ask a store manager for a till."}
          </p>
        ) : null}
        <OpenShiftForm
          tills={free.map((t) => ({
            id: t.id,
            label: t.label,
            storeName: t.storeName,
          }))}
        />
        <Table
          caption="Tills"
          rows={all}
          rowKey={(t) => t.id}
          empty={{
            title: "No tills yet",
            body: "A store manager adds tills to a store.",
          }}
          columns={[
            { label: "Store", cell: (t) => t.storeName },
            { label: "Till", cell: (t) => t.label },
            {
              label: "On it now",
              cell: (t) =>
                t.status === "retired"
                  ? "Retired"
                  : t.cashierName
                    ? `${t.cashierName}, since ${formatDateTime(t.openedAt)}`
                    : "Free",
            },
          ]}
        />
      </div>
    );
  }

  return (
    <div className="stack stack--lg">
      <PageHead
        title={`${shift.storeName}, ${shift.tillLabel}`}
        description={`Your shift opened ${formatDateTime(shift.openedAt)} · ${shift.sales} ${shift.sales === 1 ? "sale" : "sales"}`}
        actions={managerLinks}
      />
      <Till />
      <Table
        caption="Sales this shift"
        rows={shift.receipts ?? []}
        rowKey={(r) => r.number}
        href={(r) => `/pos/receipts/${r.number}`}
        empty={{
          title: "No sales yet",
          body: "Completed sales appear here.",
        }}
        columns={[
          { label: "Receipt", cell: (r) => r.number },
          { label: "Time", cell: (r) => formatDateTime(r.soldAt) },
          {
            label: "Paid by",
            cell: (r) => (r.tender === "cash" ? "Cash" : "Card"),
          },
          {
            label: "Total",
            numeric: true,
            cell: (r) => formatKobo(r.totalKobo),
          },
        ]}
      />
      <p className="text-sm text-muted">
        When your shift ends, a store manager counts the drawer and closes it.
      </p>
    </div>
  );
}
