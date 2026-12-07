"use server";

import { redirect } from "next/navigation";

import { bff } from "@/lib/bff";
import { runStaffAction, UUID, type StaffResult } from "@/lib/actions";

export type FormResult = StaffResult;

const PO = /^PO-\d{1,12}$/;
const text = (form: FormData, key: string, max = 300) =>
  String(form.get(key) ?? "")
    .trim()
    .slice(0, max);

/** Finds variants to order by SKU prefix or product name. */
export async function findVariants(q: string) {
  const term = q.trim().slice(0, 60);
  if (term.length < 2) return [];
  try {
    return (
      (await (
        await bff.api({ refresh: true })
      ).get("/api/v1/staff/purchasing/variants", { query: { q: term } })) ?? []
    );
  } catch {
    return [];
  }
}

export async function createSupplier(
  _prev: FormResult,
  form: FormData,
): Promise<FormResult> {
  const name = text(form, "name", 120);
  if (name.length < 2)
    return {
      ok: false,
      message: "Enter the supplier’s name.",
      errors: { name: "Required" },
    };
  const body = {
    name,
    rcNumber: text(form, "rcNumber", 20) || undefined,
    contactName: text(form, "contactName", 120) || undefined,
    email: text(form, "email", 254) || undefined,
    phone: text(form, "phone", 20) || undefined,
  };
  return runStaffAction(
    async () =>
      (await bff.api({ refresh: true })).post(
        "/api/v1/staff/purchasing/suppliers",
        { body },
      ),
    `${name} added.`,
  );
}

export async function setSupplierStatus(
  id: string,
  status: "active" | "on_hold" | "inactive",
  reason: string,
): Promise<StaffResult> {
  if (!UUID.test(id)) return { ok: false, message: "Unknown supplier." };
  const why = reason.trim().slice(0, 300);
  if (why.length < 3) return { ok: false, message: "Say why." };
  return runStaffAction(
    async () =>
      (await bff.api({ refresh: true })).post(
        "/api/v1/staff/purchasing/suppliers/{id}/status",
        { path: { id }, body: { status, reason: why } },
      ),
    "Supplier updated.",
  );
}

export type DraftLine = {
  variantId: string;
  condition: "new" | "uk_used" | "refurbished" | "open_box";
  quantity: number;
  unitCostKobo: number;
};

/** Saves a draft purchase order and opens it. */
export async function createOrder(input: {
  supplierId: string;
  warehouseId: string;
  expectedOn?: string;
  notes?: string;
  lines: DraftLine[];
}): Promise<StaffResult> {
  if (!UUID.test(input.supplierId) || !UUID.test(input.warehouseId))
    return { ok: false, message: "Choose a supplier and a warehouse." };
  const lines = input.lines.filter((l) => UUID.test(l.variantId)).slice(0, 100);
  if (!lines.length) return { ok: false, message: "Add at least one product." };
  if (
    lines.some(
      (l) =>
        !Number.isInteger(l.quantity) ||
        l.quantity < 1 ||
        !Number.isInteger(l.unitCostKobo) ||
        l.unitCostKobo < 1,
    )
  )
    return {
      ok: false,
      message: "Every line needs a quantity and a unit cost.",
    };
  let number = "";
  const result = await runStaffAction(async () => {
    const po = await (
      await bff.api({ refresh: true })
    ).post("/api/v1/staff/purchasing/orders", {
      body: {
        supplierId: input.supplierId,
        warehouseId: input.warehouseId,
        expectedOn:
          input.expectedOn && /^\d{4}-\d{2}-\d{2}$/.test(input.expectedOn)
            ? input.expectedOn
            : undefined,
        notes: input.notes?.trim().slice(0, 500) || undefined,
        lines,
      },
    });
    number = po.number;
  }, "Draft saved.");
  if (result.ok && number) redirect(`/purchasing/${number}`);
  return result;
}

export async function submitOrder(number: string): Promise<StaffResult> {
  if (!PO.test(number))
    return { ok: false, message: "Unknown purchase order." };
  return runStaffAction(
    async () =>
      (await bff.api({ refresh: true })).post(
        "/api/v1/staff/purchasing/orders/{number}/submit",
        { path: { number } },
      ),
    "Submitted.",
  );
}

export async function decideOrder(
  number: string,
  approve: boolean,
  reason: string,
): Promise<StaffResult> {
  if (!PO.test(number))
    return { ok: false, message: "Unknown purchase order." };
  const why = reason.trim().slice(0, 300);
  if (!approve && why.length < 3)
    return { ok: false, message: "Say why it’s rejected." };
  return runStaffAction(
    async () =>
      (await bff.api({ refresh: true })).post(
        "/api/v1/staff/purchasing/orders/{number}/decision",
        {
          path: { number },
          body: { approve, reason: why || undefined },
        },
      ),
    approve ? "Approved and sent to the supplier." : "Rejected; back to draft.",
  );
}

export async function cancelOrder(
  number: string,
  reason: string,
): Promise<StaffResult> {
  if (!PO.test(number))
    return { ok: false, message: "Unknown purchase order." };
  const why = reason.trim().slice(0, 300);
  if (why.length < 3) return { ok: false, message: "Say why." };
  return runStaffAction(
    async () =>
      (await bff.api({ refresh: true })).post(
        "/api/v1/staff/purchasing/orders/{number}/cancel",
        { path: { number }, body: { reason: why } },
      ),
    "Cancelled.",
  );
}

/**
 * Books a delivery. Each PO line arrives as `qty.<lineId>`; serialised lines also send
 * `codes.<lineId>` (one IMEI or serial per line of text).
 */
export async function receiveGoods(
  number: string,
  _prev: FormResult,
  form: FormData,
): Promise<FormResult> {
  if (!PO.test(number))
    return { ok: false, message: "Unknown purchase order." };
  const lines: {
    lineId: string;
    quantity: number;
    units?: { imei?: string; serial?: string }[];
  }[] = [];
  const errors: Record<string, string> = {};
  for (const [key, raw] of form.entries()) {
    if (!key.startsWith("qty.")) continue;
    const lineId = key.slice(4);
    if (!UUID.test(lineId) || String(raw).trim() === "") continue;
    const quantity = Number(raw);
    if (!Number.isInteger(quantity) || quantity < 0) {
      errors[key] = "Whole number";
      continue;
    }
    if (quantity === 0) continue;
    const codes = form.has(`codes.${lineId}`)
      ? String(form.get(`codes.${lineId}`) ?? "")
          .split(/\n+/)
          .map((c) => c.trim())
          .filter(Boolean)
      : null;
    if (codes && codes.length !== quantity) {
      errors[`codes.${lineId}`] =
        `Scan ${quantity} code${quantity === 1 ? "" : "s"} (you have ${codes.length})`;
      continue;
    }
    lines.push({
      lineId,
      quantity,
      units: codes?.map((c) =>
        /^\d{15}$/.test(c) ? { imei: c } : { serial: c },
      ),
    });
  }
  if (Object.keys(errors).length)
    return { ok: false, message: "Check the highlighted lines.", errors };
  if (!lines.length)
    return { ok: false, message: "Enter what arrived on at least one line." };
  return runStaffAction(
    async () =>
      (await bff.api({ refresh: true })).post(
        "/api/v1/staff/purchasing/orders/{number}/receipts",
        {
          path: { number },
          body: { lines, notes: text(form, "notes", 500) || undefined },
        },
      ),
    `Delivery booked: ${lines.reduce((t, l) => t + l.quantity, 0)} units in stock.`,
  );
}
