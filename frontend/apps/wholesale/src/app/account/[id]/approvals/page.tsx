import type { Metadata } from "next";
import { connection } from "next/server";

import { Status, Table, humanise } from "@techshop/ui/components";

import { ApprovalActions } from "@/features/business/components/AccountForms";
import {
  AccountShell,
  tone,
} from "@/features/business/components/AccountShell";
import { approvals, business } from "@/features/business/server";
import { bff } from "@/lib/bff";
import { formatDateTime, formatKobo } from "@/lib/format";

export const metadata: Metadata = {
  title: "Approvals | TechShop Wholesale & Retail",
  robots: { index: false },
};

export default async function ApprovalsPage(
  props: PageProps<"/account/[id]/approvals">,
) {
  await connection();
  const { id } = await props.params;
  await bff.requireSession(`/account/${id}/approvals`);
  const biz = await business(id);
  const rows = await approvals(id);
  const canDecide = biz.role !== "buyer";
  return (
    <AccountShell
      biz={biz}
      current="/approvals"
      title="Approvals"
      lead="Orders above a buyer’s limit wait here for an approver or admin. Nobody approves their own order."
    >
      <Table
        caption="Orders needing approval"
        rows={rows}
        rowKey={(a) => a.orderId}
        empty={{
          title: "Nothing waiting",
          body: "Orders above a buyer’s limit appear here.",
        }}
        columns={[
          { label: "Order", cell: (a) => a.orderNumber },
          {
            label: "Status",
            cell: (a) => (
              <Status label={humanise(a.status)} tone={tone(a.status)} />
            ),
          },
          {
            label: "Requested by",
            cell: (a) => (a.requestedByYou ? "You" : a.requestedBy),
          },
          {
            label: "Total",
            cell: (a) => formatKobo(a.totalKobo),
            numeric: true,
          },
          {
            label: "Their limit",
            cell: (a) => formatKobo(a.limitKobo),
            numeric: true,
          },
          { label: "Decide by", cell: (a) => formatDateTime(a.expiresAt) },
          {
            label: "Decision",
            cell: (a) =>
              a.status === "pending" && canDecide && !a.requestedByYou ? (
                <ApprovalActions businessId={id} orderId={a.orderId} />
              ) : (
                a.reason || ""
              ),
          },
        ]}
      />
    </AccountShell>
  );
}
