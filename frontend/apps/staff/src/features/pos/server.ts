import "server-only";

import { ApiError } from "@techshop/api-client";

import { bff } from "@/lib/bff";

const NO_STORE = { cache: "no-store" } as const;

export async function stores() {
  return (
    (await (
      await bff.api()
    ).get("/api/v1/staff/pos/stores", { init: NO_STORE })) ?? []
  );
}

export async function tills(storeId?: string) {
  return (
    (await (
      await bff.api()
    ).get("/api/v1/staff/pos/tills", {
      query: { storeId },
      init: NO_STORE,
    })) ?? []
  );
}

/** The signed-in person's open shift, or null when they have none. */
export async function currentShift() {
  try {
    return await (
      await bff.api()
    ).get("/api/v1/staff/pos/shifts/current", { init: NO_STORE });
  } catch (e) {
    if (e instanceof ApiError && e.status === 404) return null;
    throw e;
  }
}

export async function shifts(status?: "open" | "closed") {
  return (
    (await (
      await bff.api()
    ).get("/api/v1/staff/pos/shifts", {
      query: { status },
      init: NO_STORE,
    })) ?? []
  );
}

export async function shift(id: string) {
  return (await bff.api()).get("/api/v1/staff/pos/shifts/{id}", {
    path: { id },
    init: NO_STORE,
  });
}

export async function receipt(number: string) {
  return (await bff.api()).get("/api/v1/staff/pos/sales/{number}", {
    path: { number },
    init: NO_STORE,
  });
}
