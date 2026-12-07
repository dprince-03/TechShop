import type { Metadata } from "next";
import Link from "next/link";
import { connection } from "next/server";

import { Status, Table, humanise } from "@techshop/ui/components";

import {
  AccountShell,
  tone,
} from "@/features/business/components/AccountShell";
import { business, quotes } from "@/features/business/server";
import { bff } from "@/lib/bff";
import { formatDate, formatKobo } from "@/lib/format";

export const metadata: Metadata = {
  title: "Quotes | TechShop Wholesale & Retail",
  robots: { index: false },
};

export default async function QuotesPage(
  props: PageProps<"/account/[id]/quotes">,
) {
  await connection();
  const { id } = await props.params;
  await bff.requireSession(`/account/${id}/quotes`);
  const biz = await business(id);
  const rows = await quotes(id);
  return (
    <AccountShell
      biz={biz}
      current="/quotes"
      title="Quotes"
      lead={
        <Link href="/quote" className="link">
          Request a new quote
        </Link>
      }
    >
      <Table
        caption="Quotes"
        rows={rows}
        rowKey={(q) => q.number}
        href={(q) => `/account/${id}/quotes/${q.number}`}
        empty={{
          title: "No quotes yet",
          body: "Request a quote for bulk orders or anything we don’t list.",
        }}
        columns={[
          { label: "Quote", cell: (q) => q.number },
          {
            label: "Status",
            cell: (q) => (
              <Status label={humanise(q.status)} tone={tone(q.status)} />
            ),
          },
          { label: "Requested", cell: (q) => formatDate(q.createdAt) },
          { label: "Lines", cell: (q) => q.lines, numeric: true },
          {
            label: "Total",
            cell: (q) => (q.totalKobo ? formatKobo(q.totalKobo) : "Pricing"),
            numeric: true,
          },
          { label: "Valid until", cell: (q) => formatDate(q.validUntil) },
          { label: "Order", cell: (q) => q.orderNumber || "" },
        ]}
      />
    </AccountShell>
  );
}
