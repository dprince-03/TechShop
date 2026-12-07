import Link from "next/link";
import { notFound } from "next/navigation";
import { connection } from "next/server";

import { ApiError } from "@techshop/api-client";
import { Status, Table } from "@techshop/ui/components";

import { Details } from "@/components/Details";
import { PageHead } from "@/components/PageHead";
import { CloseShiftForm } from "@/features/pos/components/ShiftForms";
import { shift } from "@/features/pos/server";
import { can, requireStaff } from "@/features/session/server";
import { formatDateTime, formatKobo } from "@/lib/format";

export const metadata = { title: "Shift | TechShop Staff" };

const variance = (kobo: number) =>
  kobo === 0
    ? "Balanced"
    : kobo < 0
      ? `Short by ${formatKobo(-kobo)}`
      : `Over by ${formatKobo(kobo)}`;

export default async function ShiftPage(props: PageProps<"/pos/shifts/[id]">) {
  await connection();
  const me = await requireStaff("pos.sell");
  const { id } = await props.params;
  const s = await shift(id).catch((e) => {
    if (e instanceof ApiError && (e.status === 404 || e.status === 422))
      notFound();
    throw e;
  });
  const open = !s.closedAt;
  const canClose = open && can(me, "pos.close_shift");
  const own = s.cashierId === me.id;
  return (
    <div className="stack stack--lg">
      <PageHead
        title={`${s.storeName}, ${s.tillLabel}`}
        description={
          <>
            <Status
              label={open ? "Open" : "Closed"}
              tone={open ? "info" : "neutral"}
            />{" "}
            · {s.cashierName} · opened {formatDateTime(s.openedAt)}
          </>
        }
        actions={
          can(me, "pos.close_shift") ? (
            <Link className="btn btn--ghost btn--sm" href="/pos/shifts">
              All shifts
            </Link>
          ) : null
        }
      />
      <div className="grid" style={{ ["--grid-min" as string]: "22rem" }}>
        <section className="card stack" aria-label="Figures">
          <Details
            items={[
              ["Opening float", formatKobo(s.openingFloatKobo)],
              ["Sales", String(s.sales)],
              ["Card on the terminal", formatKobo(s.cardKobo)],
              [
                "Cash sales",
                s.cashSalesKobo != null
                  ? formatKobo(s.cashSalesKobo)
                  : undefined,
              ],
              [
                "Expected in the drawer",
                s.expectedCashKobo != null
                  ? formatKobo(s.expectedCashKobo)
                  : undefined,
              ],
              [
                "Counted",
                s.countedCashKobo != null
                  ? formatKobo(s.countedCashKobo)
                  : undefined,
              ],
              [
                "Difference",
                s.varianceKobo != null ? variance(s.varianceKobo) : undefined,
              ],
              [
                "Closed",
                s.closedAt
                  ? `${formatDateTime(s.closedAt)} by ${s.closedByName}`
                  : undefined,
              ],
              ["Note", s.closeNote],
            ]}
          />
          {open ? (
            <p className="text-sm text-muted">
              Cash figures stay hidden until the drawer is counted.
            </p>
          ) : null}
        </section>
        {canClose && !own ? <CloseShiftForm id={s.id} /> : null}
        {canClose && own ? (
          <p className="alert alert--warning">
            This is your own shift. Another manager must count the drawer and
            close it.
          </p>
        ) : null}
      </div>
      <Table
        caption="Sales"
        rows={s.receipts ?? []}
        rowKey={(r) => r.number}
        href={(r) => `/pos/receipts/${r.number}`}
        empty={{ title: "No sales", body: "No sales on this shift." }}
        columns={[
          { label: "Receipt", cell: (r) => r.number },
          { label: "Time", cell: (r) => formatDateTime(r.soldAt) },
          {
            label: "Paid by",
            cell: (r) => (r.tender === "cash" ? "Cash" : "Card"),
          },
          { label: "Lines", numeric: true, cell: (r) => r.lines },
          {
            label: "Total",
            numeric: true,
            cell: (r) => formatKobo(r.totalKobo),
          },
        ]}
      />
    </div>
  );
}
