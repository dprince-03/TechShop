"use server";

import { bff } from "@/lib/bff";
import { runStaffAction, UUID, type StaffResult } from "@/lib/actions";

export type FormResult = StaffResult;

const QUOTE_NUMBER = /^[A-Z]{1,4}-?\d{1,10}$/i;
const text = (form: FormData, key: string, max = 300) =>
  String(form.get(key) ?? "")
    .trim()
    .slice(0, max);
/** Naira as typed ("1,250,000.50") to kobo; NaN when it isn't a positive amount. */
const toKobo = (raw: string) => {
  const n = Number(raw.replace(/[,\s₦]/g, ""));
  return Number.isFinite(n) && n > 0 ? Math.round(n * 100) : NaN;
};

/** Verify, reject, suspend or reactivate a business (a reason is kept and shown to it). */
export async function setBusinessStatus(
  id: string,
  status: "active" | "suspended" | "rejected",
  reason: string,
): Promise<StaffResult> {
  if (!UUID.test(id)) return { ok: false, message: "Unknown business." };
  const why = reason.trim().slice(0, 300);
  if (status !== "active" && why.length < 3)
    return { ok: false, message: "Say why." };
  return runStaffAction(
    async () =>
      (await bff.api({ refresh: true })).post(
        "/api/v1/staff/b2b/businesses/{businessId}/status",
        {
          path: { businessId: id },
          body: { status, reason: why || "Verified" },
        },
      ),
    status === "active"
      ? "Business is active."
      : status === "rejected"
        ? "Business rejected."
        : "Business suspended.",
  );
}

export async function assignManager(
  id: string,
  managerId: string,
): Promise<StaffResult> {
  if (!UUID.test(id) || (managerId && !UUID.test(managerId)))
    return { ok: false, message: "Unknown business or manager." };
  return runStaffAction(
    async () =>
      (await bff.api({ refresh: true })).post(
        "/api/v1/staff/b2b/businesses/{businessId}/manager",
        {
          path: { businessId: id },
          body: { managerId: managerId || undefined },
        },
      ),
    managerId ? "Account manager assigned." : "Account manager removed.",
  );
}

/** Step 1 of credit: propose a limit and term (someone else decides). */
export async function proposeCredit(
  id: string,
  _prev: FormResult,
  form: FormData,
): Promise<FormResult> {
  if (!UUID.test(id)) return { ok: false, message: "Unknown business." };
  const limitKobo = toKobo(text(form, "limit", 20));
  const termDays = Number(form.get("termDays"));
  const note = text(form, "note");
  if (Number.isNaN(limitKobo))
    return {
      ok: false,
      message: "Enter the limit in naira.",
      errors: { limit: "Enter an amount" },
    };
  if (![7, 14, 30, 60, 90].includes(termDays))
    return { ok: false, message: "Choose a payment term." };
  if (note.length < 3)
    return {
      ok: false,
      message: "Note why this limit (the approver reads it).",
      errors: { note: "Required" },
    };
  return runStaffAction(
    async () =>
      (await bff.api({ refresh: true })).post(
        "/api/v1/staff/b2b/businesses/{businessId}/credit/proposal",
        {
          path: { businessId: id },
          body: {
            limitKobo,
            termDays: termDays as 7 | 14 | 30 | 60 | 90,
            note,
          },
        },
      ),
    "Proposal saved. Another approver decides it.",
  );
}

/** Step 2 of credit: approve or decline someone else's proposal. */
export async function decideCredit(
  id: string,
  approve: boolean,
  note: string,
): Promise<StaffResult> {
  if (!UUID.test(id)) return { ok: false, message: "Unknown business." };
  const why = note.trim().slice(0, 300);
  if (!approve && why.length < 3)
    return { ok: false, message: "Say why it’s declined." };
  return runStaffAction(
    async () =>
      (await bff.api({ refresh: true })).post(
        "/api/v1/staff/b2b/businesses/{businessId}/credit/decision",
        {
          path: { businessId: id },
          body: { approve, note: why || undefined },
        },
      ),
    approve ? "Credit approved." : "Credit declined.",
  );
}

export async function setCreditStatus(
  id: string,
  status: "approved" | "on_hold" | "suspended" | "closed",
  reason: string,
): Promise<StaffResult> {
  if (!UUID.test(id)) return { ok: false, message: "Unknown business." };
  const why = reason.trim().slice(0, 300);
  if (why.length < 3) return { ok: false, message: "Say why." };
  return runStaffAction(
    async () =>
      (await bff.api({ refresh: true })).post(
        "/api/v1/staff/b2b/businesses/{businessId}/credit/status",
        {
          path: { businessId: id },
          body: { status, reason: why },
        },
      ),
    status === "approved" ? "Credit reinstated." : "Credit line updated.",
  );
}

/** Records a cleared cheque or direct bank transfer against the business. */
export async function recordPayment(
  id: string,
  _prev: FormResult,
  form: FormData,
): Promise<FormResult> {
  if (!UUID.test(id)) return { ok: false, message: "Unknown business." };
  const method = form.get("method") === "cheque" ? "cheque" : "bank_transfer";
  const reference = text(form, "reference", 60);
  const amountKobo = toKobo(text(form, "amount", 20));
  const receivedOn = text(form, "receivedOn", 10);
  const invoiceNumber = text(form, "invoiceNumber", 30).toUpperCase();
  const note = text(form, "note");
  const errors: Record<string, string> = {};
  if (reference.length < 3)
    errors.reference = "Enter the bank reference or cheque number";
  if (Number.isNaN(amountKobo)) errors.amount = "Enter the amount in naira";
  if (!/^\d{4}-\d{2}-\d{2}$/.test(receivedOn))
    errors.receivedOn = "Enter the date it cleared";
  if (Object.keys(errors).length)
    return { ok: false, message: "Check the highlighted fields.", errors };
  return runStaffAction(
    async () =>
      (await bff.api({ refresh: true })).post(
        "/api/v1/staff/b2b/businesses/{businessId}/receipts",
        {
          path: { businessId: id },
          body: {
            method,
            reference,
            amountKobo,
            receivedOn,
            invoiceNumber: invoiceNumber || undefined,
            note: note || undefined,
          },
        },
      ),
    "Payment recorded and applied.",
  );
}

export async function claimQuote(number: string): Promise<StaffResult> {
  if (!QUOTE_NUMBER.test(number))
    return { ok: false, message: "Unknown quote." };
  return runStaffAction(
    async () =>
      (await bff.api({ refresh: true })).post(
        "/api/v1/staff/b2b/quotes/{number}/claim",
        { path: { number } },
      ),
    "The quote is yours.",
  );
}

export async function sendQuote(number: string): Promise<StaffResult> {
  if (!QUOTE_NUMBER.test(number))
    return { ok: false, message: "Unknown quote." };
  return runStaffAction(
    async () =>
      (await bff.api({ refresh: true })).post(
        "/api/v1/staff/b2b/quotes/{number}/send",
        { path: { number } },
      ),
    "Quote sent to the customer.",
  );
}

export async function closeQuote(
  number: string,
  reason: string,
): Promise<StaffResult> {
  if (!QUOTE_NUMBER.test(number))
    return { ok: false, message: "Unknown quote." };
  const why = reason.trim().slice(0, 300);
  if (why.length < 3)
    return { ok: false, message: "Say why (the customer reads it)." };
  return runStaffAction(
    async () =>
      (await bff.api({ refresh: true })).post(
        "/api/v1/staff/b2b/quotes/{number}/close",
        { path: { number }, body: { reason: why } },
      ),
    "Request closed.",
  );
}

/**
 * Saves the priced lines. Each requested line arrives as listingId/quantity/price fields
 * (`line.<i>.*`); lines without a listing can't be quoted (TechShop listings only).
 */
export async function priceQuote(
  number: string,
  _prev: FormResult,
  form: FormData,
): Promise<FormResult> {
  if (!QUOTE_NUMBER.test(number))
    return { ok: false, message: "Unknown quote." };
  const count = Number(form.get("lineCount") ?? 0);
  const lines: {
    listingId: string;
    quantity: number;
    unitPriceKobo: number;
    description: string;
  }[] = [];
  const errors: Record<string, string> = {};
  for (let i = 0; i < count && i < 100; i++) {
    const listingId = text(form, `line.${i}.listingId`, 36);
    if (!UUID.test(listingId)) continue;
    const quantity = Number(form.get(`line.${i}.quantity`));
    const unitPriceKobo = toKobo(text(form, `line.${i}.price`, 20));
    if (!Number.isInteger(quantity) || quantity < 1)
      errors[`line.${i}.quantity`] = "Whole number";
    if (Number.isNaN(unitPriceKobo))
      errors[`line.${i}.price`] = "Enter a price";
    lines.push({
      listingId,
      quantity,
      unitPriceKobo,
      description: text(form, `line.${i}.description`, 200),
    });
  }
  const deliveryFee = text(form, "deliveryFee", 20);
  const deliveryFeeKobo =
    deliveryFee === "" || deliveryFee === "0" ? 0 : toKobo(deliveryFee);
  const validUntil = text(form, "validUntil", 10);
  if (Number.isNaN(deliveryFeeKobo)) errors.deliveryFee = "Enter a fee or 0";
  if (!/^\d{4}-\d{2}-\d{2}$/.test(validUntil))
    errors.validUntil = "Choose a date";
  if (!lines.length)
    return {
      ok: false,
      message:
        "Price at least one line (only TechShop listings can be quoted).",
    };
  if (Object.keys(errors).length)
    return { ok: false, message: "Check the highlighted fields.", errors };
  return runStaffAction(
    async () =>
      (await bff.api({ refresh: true })).put(
        "/api/v1/staff/b2b/quotes/{number}/pricing",
        {
          path: { number },
          body: {
            lines,
            deliveryFeeKobo,
            validUntil,
            staffNote: text(form, "staffNote", 500) || undefined,
          },
        },
      ),
    "Pricing saved. Check it, then send.",
  );
}
