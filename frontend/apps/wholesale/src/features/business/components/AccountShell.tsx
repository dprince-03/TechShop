import Link from "next/link";
import type { ReactNode } from "react";

import {
  PageHeader,
  Status,
  humanise,
  type Tone,
} from "@techshop/ui/components";

type Biz = { id: string; legalName: string; role: string; status: string };

const LINKS: [string, string, string[]?][] = [
  ["", "Overview"],
  ["/quotes", "Quotes"],
  ["/invoices", "Invoices"],
  ["/payments", "Payments"],
  ["/approvals", "Approvals"],
  ["/credit", "Credit"],
  ["/team", "Team", ["admin"]],
];

export const tone = (s?: string): Tone =>
  (
    ({
      active: "success",
      approved: "success",
      paid: "success",
      accepted: "success",
      sent: "info",
      issued: "info",
      requested: "info",
      drafting: "info",
      pending: "warning",
      pending_verification: "warning",
      partially_paid: "warning",
      on_hold: "warning",
      overdue: "danger",
      suspended: "danger",
      rejected: "danger",
    }) as Record<string, Tone>
  )[s ?? ""] ?? "neutral";

/** Every business-account page: the business name, its status, and the section links. */
export function AccountShell({
  biz,
  current,
  title,
  lead,
  children,
}: {
  biz: Biz;
  current: string;
  title: string;
  lead?: ReactNode;
  children: ReactNode;
}) {
  const base = `/account/${biz.id}`;
  return (
    <main id="main" className="section section--page">
      <div className="container stack stack--lg">
        <PageHeader
          eyebrow={biz.legalName}
          title={title}
          lead={lead}
          breadcrumbs={[
            { label: "Home", href: "/" },
            { label: "Account", href: "/account" },
            ...(current
              ? [{ label: biz.legalName, href: base }, { label: title }]
              : [{ label: biz.legalName }]),
          ]}
        />
        <div className="cluster">
          <Status label={humanise(biz.status)} tone={tone(biz.status)} />
          <span className="text-sm text-muted">
            You’re {biz.role === "admin" ? "an admin" : `a ${biz.role}`}
          </span>
        </div>
        <nav
          aria-label="Business account"
          className="scroller"
          style={{ ["--scroller-item" as string]: "auto" }}
        >
          {LINKS.filter(
            ([, , roles]) => !roles || roles.includes(biz.role),
          ).map(([href, label]) => (
            <Link
              key={href}
              href={`${base}${href}`}
              className={`btn btn--sm ${current === href ? "btn--inverse" : "btn--ghost"}`}
              aria-current={current === href ? "page" : undefined}
            >
              {label}
            </Link>
          ))}
        </nav>
        {children}
      </div>
    </main>
  );
}
