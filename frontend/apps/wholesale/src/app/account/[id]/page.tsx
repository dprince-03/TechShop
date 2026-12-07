import type { Metadata } from "next";
import Link from "next/link";
import { connection } from "next/server";

import { AccountShell } from "@/features/business/components/AccountShell";
import {
  approvals,
  business,
  credit,
  invoices,
  quotes,
} from "@/features/business/server";
import { bff } from "@/lib/bff";
import { formatKobo } from "@/lib/format";

export const metadata: Metadata = {
  title: "Business account | TechShop Wholesale & Retail",
  robots: { index: false },
};

export default async function BusinessHome(props: PageProps<"/account/[id]">) {
  await connection();
  const { id } = await props.params;
  const sp = await props.searchParams;
  await bff.requireSession(`/account/${id}`);
  const biz = await business(id);
  const active = biz.status === "active";
  const [open, qs, cr, pending] = active
    ? await Promise.all([
        invoices(id, "open"),
        quotes(id),
        credit(id),
        approvals(id, "pending"),
      ])
    : [[], [], null, []];
  const owed = open.reduce((n, i) => n + i.balanceKobo, 0);
  const overdue = open.filter((i) => i.status === "overdue").length;
  const toReview = qs.filter((q) => q.status === "sent").length;
  return (
    <AccountShell biz={biz} current="" title="Overview">
      {sp.registered ? (
        <p className="alert alert--success" role="status">
          Registered. Our team checks your details, usually within one working
          day; we’ll let you know.
        </p>
      ) : null}
      {!active ? (
        <div className="card card--roomy stack stack--sm">
          <h2 className="text-xl">
            {biz.status === "pending_verification"
              ? "Waiting for verification"
              : "This account isn’t active"}
          </h2>
          <p className="text-muted">
            {biz.status === "pending_verification"
              ? "You can request quotes now. Trade prices, ordering on account and credit open once we’ve checked your details."
              : biz.statusReason ||
                "Contact us if you think this is a mistake."}
          </p>
          <div>
            <Link className="btn btn--secondary btn--sm" href="/quote">
              Request a quote
            </Link>
          </div>
        </div>
      ) : (
        <div className="grid" style={{ ["--grid-min" as string]: "14rem" }}>
          <Link
            href={`/account/${id}/invoices`}
            className="card card--interactive stack stack--sm"
          >
            <span className="text-sm text-muted">Owed on invoices</span>
            <strong className="text-xl tabular-nums">{formatKobo(owed)}</strong>
            <span className="text-sm">
              {overdue ? `${overdue} overdue` : `${open.length} open`}
            </span>
          </Link>
          <Link
            href={`/account/${id}/credit`}
            className="card card--interactive stack stack--sm"
          >
            <span className="text-sm text-muted">Credit available</span>
            <strong className="text-xl tabular-nums">
              {cr && cr.status === "approved"
                ? formatKobo(cr.availableKobo)
                : "None"}
            </strong>
            <span className="text-sm">
              {cr && cr.status === "approved"
                ? `of ${formatKobo(cr.limitKobo)}, ${cr.termDays} days`
                : "Apply for terms"}
            </span>
          </Link>
          <Link
            href={`/account/${id}/quotes`}
            className="card card--interactive stack stack--sm"
          >
            <span className="text-sm text-muted">Quotes to review</span>
            <strong className="text-xl tabular-nums">{toReview}</strong>
            <span className="text-sm">{qs.length} in all</span>
          </Link>
          <Link
            href={`/account/${id}/approvals`}
            className="card card--interactive stack stack--sm"
          >
            <span className="text-sm text-muted">
              Orders waiting for approval
            </span>
            <strong className="text-xl tabular-nums">{pending.length}</strong>
            <span className="text-sm">
              {biz.role === "buyer"
                ? "Your approver decides"
                : "You can decide"}
            </span>
          </Link>
        </div>
      )}
      <dl className="card stack stack--sm">
        <div className="cluster">
          <dt className="text-muted">Registered name</dt>
          <dd>{biz.legalName}</dd>
        </div>
        {biz.rcNumber ? (
          <div className="cluster">
            <dt className="text-muted">RC number</dt>
            <dd>{biz.rcNumber}</dd>
          </div>
        ) : null}
        {biz.tin ? (
          <div className="cluster">
            <dt className="text-muted">TIN</dt>
            <dd>{biz.tin}</dd>
          </div>
        ) : null}
        <div className="cluster">
          <dt className="text-muted">Address</dt>
          <dd>
            {biz.addressLine}, {biz.city} ({biz.stateCode})
          </dd>
        </div>
        {biz.approvalLimitKobo ? (
          <div className="cluster">
            <dt className="text-muted">Your order limit</dt>
            <dd className="tabular-nums">
              {formatKobo(biz.approvalLimitKobo)}
            </dd>
          </div>
        ) : null}
      </dl>
    </AccountShell>
  );
}
