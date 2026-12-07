import type { Metadata } from "next";
import { connection } from "next/server";

import { Status, Table, humanise } from "@techshop/ui/components";

import {
  AccountShell,
  tone,
} from "@/features/business/components/AccountShell";
import { business, invoices } from "@/features/business/server";
import { bff } from "@/lib/bff";
import { formatDate, formatKobo } from "@/lib/format";

export const metadata: Metadata = {
  title: "Invoices | TechShop Wholesale & Retail",
  robots: { index: false },
};

export default async function InvoicesPage(
  props: PageProps<"/account/[id]/invoices">,
) {
  await connection();
  const { id } = await props.params;
  const sp = await props.searchParams;
  await bff.requireSession(`/account/${id}/invoices`);
  const biz = await business(id);
  const onlyOpen = sp.show !== "all";
  const rows = await invoices(id, onlyOpen ? "open" : undefined);
  return (
    <AccountShell biz={biz} current="/invoices" title="Invoices">
      <div className="cluster">
        <a
          className={`btn btn--sm ${onlyOpen ? "btn--secondary" : "btn--ghost"}`}
          href={`/account/${id}/invoices`}
        >
          To pay
        </a>
        <a
          className={`btn btn--sm ${onlyOpen ? "btn--ghost" : "btn--secondary"}`}
          href={`/account/${id}/invoices?show=all`}
        >
          All
        </a>
      </div>
      <Table
        caption={onlyOpen ? "Invoices to pay" : "All invoices"}
        rows={rows}
        rowKey={(i) => i.number}
        href={(i) => `/account/${id}/invoices/${i.number}`}
        empty={{
          title: onlyOpen ? "Nothing to pay" : "No invoices yet",
          body: "Invoices for orders on account appear here when they ship.",
        }}
        columns={[
          { label: "Invoice", cell: (i) => i.number },
          { label: "Order", cell: (i) => i.orderNumber },
          {
            label: "Status",
            cell: (i) => (
              <Status
                label={
                  i.daysOverdue > 0
                    ? `Overdue ${i.daysOverdue} days`
                    : humanise(i.status)
                }
                tone={tone(i.status)}
              />
            ),
          },
          { label: "Issued", cell: (i) => formatDate(i.issuedAt) },
          { label: "Due", cell: (i) => formatDate(i.dueAt) },
          {
            label: "Total",
            cell: (i) => formatKobo(i.totalKobo),
            numeric: true,
          },
          {
            label: "Balance",
            cell: (i) => formatKobo(i.balanceKobo),
            numeric: true,
          },
        ]}
      />
    </AccountShell>
  );
}
