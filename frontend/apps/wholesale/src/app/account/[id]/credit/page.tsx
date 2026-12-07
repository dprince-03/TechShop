import type { Metadata } from "next";
import { connection } from "next/server";

import { Status, humanise } from "@techshop/ui/components";

import { CreditForm } from "@/features/business/components/AccountForms";
import {
  AccountShell,
  tone,
} from "@/features/business/components/AccountShell";
import { business, credit } from "@/features/business/server";
import { bff } from "@/lib/bff";
import { formatDate, formatKobo } from "@/lib/format";

export const metadata: Metadata = {
  title: "Credit | TechShop Wholesale & Retail",
  robots: { index: false },
};

export default async function CreditPage(
  props: PageProps<"/account/[id]/credit">,
) {
  await connection();
  const { id } = await props.params;
  await bff.requireSession(`/account/${id}/credit`);
  const biz = await business(id);
  const cr = biz.status === "active" ? await credit(id) : null;
  const canApply =
    biz.role === "admin" &&
    biz.status === "active" &&
    cr &&
    ["none", "declined", "closed"].includes(cr.status);
  return (
    <AccountShell
      biz={biz}
      current="/credit"
      title="Credit terms"
      lead="Approved businesses receive goods now and pay the invoice within their term."
    >
      {cr && cr.status !== "none" ? (
        <div className="card card--roomy stack stack--sm">
          <Status label={humanise(cr.status)} tone={tone(cr.status)} />
          {cr.status === "approved" || cr.status === "on_hold" ? (
            <dl className="stack stack--sm tabular-nums">
              <div className="cluster">
                <dt className="text-muted">Limit</dt>
                <dd>{formatKobo(cr.limitKobo)}</dd>
              </div>
              <div className="cluster">
                <dt className="text-muted">In use</dt>
                <dd>{formatKobo(cr.usedKobo)}</dd>
              </div>
              <div className="cluster">
                <dt className="text-muted">Available</dt>
                <dd>
                  <strong>{formatKobo(cr.availableKobo)}</strong>
                </dd>
              </div>
              <div className="cluster">
                <dt className="text-muted">Pay within</dt>
                <dd>{cr.termDays} days of the invoice</dd>
              </div>
              {cr.approvedAt ? (
                <div className="cluster">
                  <dt className="text-muted">Approved</dt>
                  <dd>{formatDate(cr.approvedAt)}</dd>
                </div>
              ) : null}
            </dl>
          ) : null}
          {cr.status === "applied" ||
          cr.status === "proposed" ||
          cr.changePending ? (
            <p className="text-muted">
              {cr.requestedLimitKobo
                ? `You asked for ${formatKobo(cr.requestedLimitKobo)}. `
                : ""}
              Our credit team is reviewing it; a second person signs off every
              limit.
            </p>
          ) : null}
          {cr.holdReason ? (
            <p className="text-muted">On hold: {cr.holdReason}</p>
          ) : null}
          {cr.decisionNote ? (
            <p className="text-muted">{cr.decisionNote}</p>
          ) : null}
        </div>
      ) : null}
      {biz.status !== "active" ? (
        <p className="text-muted">
          Credit opens once your business is verified.
        </p>
      ) : null}
      {canApply ? (
        <section className="card card--roomy stack" aria-labelledby="apply">
          <h2 id="apply" className="text-xl">
            Apply for credit
          </h2>
          <CreditForm businessId={id} />
        </section>
      ) : cr && cr.status === "none" && biz.role !== "admin" ? (
        <p className="text-muted">An admin of this business can apply.</p>
      ) : null}
    </AccountShell>
  );
}
