import "server-only";

import { bff } from "@/lib/bff";

const NO_STORE = { cache: "no-store" } as const;

type BusinessStatus =
  "pending_verification" | "active" | "suspended" | "rejected";
const BUSINESS_STATUSES: BusinessStatus[] = [
  "pending_verification",
  "active",
  "suspended",
  "rejected",
];

/** Business accounts, waiting verification first. */
export async function listBusinesses(rawStatus?: string, q?: string) {
  const status = BUSINESS_STATUSES.find((s) => s === rawStatus);
  return (
    (await (
      await bff.api()
    ).get("/api/v1/staff/b2b/businesses", {
      query: { status, q: q?.trim().slice(0, 80) || undefined },
      init: NO_STORE,
    })) ?? []
  );
}

/** A business with its members, credit line and money received. */
export async function businessDetail(id: string) {
  const api = await bff.api();
  const path = { businessId: id };
  const [business, credit, receipts] = await Promise.all([
    api.get("/api/v1/staff/b2b/businesses/{businessId}", {
      path,
      init: NO_STORE,
    }),
    api.get("/api/v1/staff/b2b/businesses/{businessId}/credit", {
      path,
      init: NO_STORE,
    }),
    api.get("/api/v1/staff/b2b/businesses/{businessId}/receipts", {
      path,
      init: NO_STORE,
    }),
  ]);
  return { business, credit, receipts: receipts ?? [] };
}

export async function accountManagers() {
  return (
    (await (
      await bff.api()
    ).get("/api/v1/staff/b2b/account-managers", { init: NO_STORE })) ?? []
  );
}

type QuoteStatus =
  | "open"
  | "requested"
  | "drafting"
  | "sent"
  | "accepted"
  | "declined"
  | "expired";
const QUOTE_STATUSES: QuoteStatus[] = [
  "open",
  "requested",
  "drafting",
  "sent",
  "accepted",
  "declined",
  "expired",
];

/** The quote queue; "open" is everything still to be worked on. */
export async function listQuotes(rawStatus?: string, mine?: boolean) {
  const status = QUOTE_STATUSES.find((s) => s === rawStatus) ?? "open";
  return (
    (await (
      await bff.api()
    ).get("/api/v1/staff/b2b/quotes", {
      query: { status, mine: mine || undefined },
      init: NO_STORE,
    })) ?? []
  );
}

export async function quoteDetail(number: string) {
  return (await bff.api()).get("/api/v1/staff/b2b/quotes/{number}", {
    path: { number },
    init: NO_STORE,
  });
}

type CreditFilter =
  "waiting" | "approved" | "on_hold" | "suspended" | "declined" | "closed";
const CREDIT_FILTERS: CreditFilter[] = [
  "waiting",
  "approved",
  "on_hold",
  "suspended",
  "declined",
  "closed",
];

/** Credit lines; "waiting" lists applications and proposals needing a decision. */
export async function listCredit(rawStatus?: string) {
  const status = CREDIT_FILTERS.find((s) => s === rawStatus) ?? "waiting";
  return (
    (await (
      await bff.api()
    ).get("/api/v1/staff/b2b/credit", { query: { status }, init: NO_STORE })) ??
    []
  );
}

/** Receivables: open invoices (overdue first) and the ageing summary. */
export async function receivables() {
  const api = await bff.api();
  const [invoices, ageing] = await Promise.all([
    api.get("/api/v1/staff/b2b/invoices", {
      query: { status: "open" },
      init: NO_STORE,
    }),
    api.get("/api/v1/staff/b2b/receivables/ageing", { init: NO_STORE }),
  ]);
  return { invoices: invoices ?? [], ageing: ageing ?? [] };
}

export async function invoiceDetail(number: string) {
  return (await bff.api()).get("/api/v1/staff/b2b/invoices/{number}", {
    path: { number },
    init: NO_STORE,
  });
}
