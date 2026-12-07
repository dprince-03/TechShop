"use server";

import { ApiError, type Schema } from "@techshop/api-client";
import { failure } from "@techshop/bff";

import { bff } from "@/lib/bff";
import { runStaffAction, UUID, type StaffResult } from "@/lib/actions";

export type FormResult = StaffResult;
export type PosItem = Schema<"PosItem">;

const text = (form: FormData, key: string, max = 300) =>
  String(form.get(key) ?? "")
    .trim()
    .slice(0, max);
/** Naira as typed ("20,000" or "20000.50") to kobo; zero allowed; NaN when not an amount. */
const toKobo = (raw: string) => {
  const n = Number(raw.replace(/[,\s₦]/g, "") || "0");
  return Number.isFinite(n) && n >= 0 ? Math.round(n * 100) : NaN;
};

/** Open a shift on a till with the cash already in the drawer. */
export async function openShift(
  _prev: FormResult,
  form: FormData,
): Promise<FormResult> {
  const tillId = text(form, "tillId", 40);
  const openingFloatKobo = toKobo(text(form, "float", 20));
  if (!UUID.test(tillId))
    return {
      ok: false,
      message: "Choose a till.",
      errors: { tillId: "Choose a till" },
    };
  if (Number.isNaN(openingFloatKobo))
    return {
      ok: false,
      message: "Enter the cash in the drawer, in naira.",
      errors: { float: "Enter an amount, for example 20000" },
    };
  return runStaffAction(
    async () =>
      (await bff.api({ refresh: true })).post("/api/v1/staff/pos/shifts", {
        body: { tillId, openingFloatKobo },
      }),
    "Shift opened. You can start selling.",
  );
}

/** Close someone else's shift with the cash counted in the drawer. */
export async function closeShift(
  id: string,
  _prev: FormResult,
  form: FormData,
): Promise<FormResult> {
  if (!UUID.test(id)) return { ok: false, message: "Unknown shift." };
  const counted = text(form, "counted", 20);
  const countedCashKobo = toKobo(counted);
  if (!counted || Number.isNaN(countedCashKobo))
    return {
      ok: false,
      message: "Enter the cash you counted, in naira.",
      errors: { counted: "Enter the amount counted" },
    };
  return runStaffAction(
    async () =>
      (await bff.api({ refresh: true })).post(
        "/api/v1/staff/pos/shifts/{id}/close",
        {
          path: { id },
          body: {
            countedCashKobo,
            note: text(form, "note", 500) || undefined,
          },
        },
      ),
    "Shift closed.",
  );
}

/** Add a till to a store. */
export async function addTill(
  _prev: FormResult,
  form: FormData,
): Promise<FormResult> {
  const storeId = text(form, "storeId", 40);
  const label = text(form, "label", 40);
  if (!UUID.test(storeId))
    return {
      ok: false,
      message: "Choose a store.",
      errors: { storeId: "Choose a store" },
    };
  if (!label)
    return {
      ok: false,
      message: "Name the till.",
      errors: { label: "For example, Till 3" },
    };
  return runStaffAction(
    async () =>
      (await bff.api({ refresh: true })).post("/api/v1/staff/pos/tills", {
        body: { storeId, label },
      }),
    `${label} added.`,
  );
}

export async function setTillStatus(
  id: string,
  status: "active" | "retired",
): Promise<StaffResult> {
  if (!UUID.test(id)) return { ok: false, message: "Unknown till." };
  return runStaffAction(
    async () =>
      (await bff.api({ refresh: true })).post(
        "/api/v1/staff/pos/tills/{id}/status",
        { path: { id }, body: { status } },
      ),
    status === "retired" ? "Till retired." : "Till back in use.",
  );
}

export type LookupResult =
  { ok: true; items: PosItem[] } | { ok: false; message: string };

/** What a scanned or typed code sells as at the caller's till. */
export async function lookup(code: string): Promise<LookupResult> {
  const c = code.trim().slice(0, 60);
  if (!c) return { ok: false, message: "Scan or type a code." };
  try {
    const items = await (
      await bff.api({ refresh: true })
    ).get("/api/v1/staff/pos/items", { query: { code: c } });
    return { ok: true, items: items ?? [] };
  } catch (e) {
    if (e instanceof ApiError && e.status === 404)
      return { ok: false, message: `Nothing found for “${c}”.` };
    return {
      ok: false,
      message: failure(e).message ?? "That code couldn’t be checked.",
    };
  }
}

export type SaleRequest = {
  key: string;
  lines: { listingId: string; quantity?: number; units?: string[] }[];
  tender: "cash" | "card_terminal";
  tenderedKobo?: number;
  terminalReference?: string;
  customerPhone?: string;
};

export type SaleResult =
  { ok: true; number: string } | { ok: false; message: string };

/** Record the sale. The key stays the same for retries of one sale, so it is never taken twice. */
export async function completeSale(input: SaleRequest): Promise<SaleResult> {
  if (!UUID.test(input.key))
    return { ok: false, message: "Reload the page and try again." };
  if (input.lines.length === 0 || input.lines.length > 50)
    return { ok: false, message: "Scan at least one item." };
  for (const l of input.lines) {
    if (!UUID.test(l.listingId))
      return { ok: false, message: "Remove the unknown item and try again." };
  }
  try {
    const sale = await (
      await bff.api({ refresh: true })
    ).post("/api/v1/staff/pos/sales", {
      idempotencyKey: input.key,
      body: {
        lines: input.lines,
        tender: input.tender,
        tenderedKobo: input.tender === "cash" ? input.tenderedKobo : undefined,
        terminalReference:
          input.tender === "card_terminal"
            ? input.terminalReference?.trim().slice(0, 40)
            : undefined,
        customerPhone: input.customerPhone?.trim().slice(0, 20) || undefined,
      },
    });
    return { ok: true, number: sale.number };
  } catch (e) {
    return {
      ok: false,
      message: failure(e).message ?? "The sale wasn’t recorded. Try again.",
    };
  }
}
