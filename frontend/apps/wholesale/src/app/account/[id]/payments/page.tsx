import type { Metadata } from "next";
import { connection } from "next/server";

import { ApiError } from "@techshop/api-client";
import { Table, humanise } from "@techshop/ui/components";

import { TransferAccountForm } from "@/features/business/components/AccountForms";
import { AccountShell } from "@/features/business/components/AccountShell";
import {
  business,
  receipts,
  transferAccount,
} from "@/features/business/server";
import { bff } from "@/lib/bff";
import { formatDate, formatKobo } from "@/lib/format";

export const metadata: Metadata = {
  title: "Payments | TechShop Wholesale & Retail",
  robots: { index: false },
};

const SOURCE: Record<string, string> = {
  payment: "Card or one-time transfer",
  reserved_account: "Transfer account",
  manual: "Recorded by finance",
  credit_note: "Credit note",
};

export default async function PaymentsPage(
  props: PageProps<"/account/[id]/payments">,
) {
  await connection();
  const { id } = await props.params;
  await bff.requireSession(`/account/${id}/payments`);
  const biz = await business(id);
  const [rows, account] = await Promise.all([
    receipts(id),
    transferAccount(id).catch((e) => {
      if (e instanceof ApiError && e.status === 404) return null;
      throw e;
    }),
  ]);
  return (
    <AccountShell biz={biz} current="/payments" title="Payments">
      <section className="card card--roomy stack" aria-labelledby="transfer">
        <h2 id="transfer" className="text-xl">
          Your transfer account
        </h2>
        {account ? (
          <>
            <dl className="stack stack--sm tabular-nums">
              <div className="cluster">
                <dt className="text-muted">Bank</dt>
                <dd>{account.bankName}</dd>
              </div>
              <div className="cluster">
                <dt className="text-muted">Account number</dt>
                <dd>
                  <strong>{account.accountNumber}</strong>
                </dd>
              </div>
              <div className="cluster">
                <dt className="text-muted">Account name</dt>
                <dd>{account.accountName}</dd>
              </div>
            </dl>
            <p className="text-sm text-muted">
              {account.hint ||
                "Money sent here pays your oldest open invoices first; anything extra is held for the next one."}
            </p>
          </>
        ) : biz.role === "admin" && biz.status === "active" ? (
          <>
            <p className="text-muted">
              A permanent account number for this business. Transfers to it are
              matched to your invoices automatically.
            </p>
            <TransferAccountForm businessId={id} />
          </>
        ) : (
          <p className="text-muted">
            Not set up yet. An admin of this business can open one.
          </p>
        )}
      </section>
      <Table
        caption="Money received"
        rows={rows}
        rowKey={(r) => r.id}
        empty={{
          title: "No payments yet",
          body: "Payments against your invoices appear here.",
        }}
        columns={[
          { label: "Received", cell: (r) => formatDate(r.receivedAt) },
          { label: "How", cell: (r) => SOURCE[r.source] ?? humanise(r.source) },
          {
            label: "Reference",
            cell: (r) => r.providerReference || r.narration || "",
          },
          {
            label: "Amount",
            cell: (r) => formatKobo(r.amountKobo),
            numeric: true,
          },
          {
            label: "Held on account",
            cell: (r) => (r.onAccountKobo ? formatKobo(r.onAccountKobo) : ""),
            numeric: true,
          },
        ]}
      />
    </AccountShell>
  );
}
