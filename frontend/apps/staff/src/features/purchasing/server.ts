import "server-only";

import { bff } from "@/lib/bff";

const NO_STORE = { cache: "no-store" } as const;

type PoStatus =
  | "draft"
  | "awaiting_approval"
  | "sent"
  | "partially_received"
  | "received"
  | "cancelled";
const PO_STATUSES: PoStatus[] = [
  "draft",
  "awaiting_approval",
  "sent",
  "partially_received",
  "received",
  "cancelled",
];

export async function listOrders(rawStatus?: string) {
  const status = PO_STATUSES.find((s) => s === rawStatus);
  return (
    (await (
      await bff.api()
    ).get("/api/v1/staff/purchasing/orders", {
      query: { status },
      init: NO_STORE,
    })) ?? []
  );
}

export async function orderDetail(number: string) {
  return (await bff.api()).get("/api/v1/staff/purchasing/orders/{number}", {
    path: { number },
    init: NO_STORE,
  });
}

export async function listSuppliers(status?: "active") {
  return (
    (await (
      await bff.api()
    ).get("/api/v1/staff/purchasing/suppliers", {
      query: { status },
      init: NO_STORE,
    })) ?? []
  );
}

export async function listWarehouses() {
  return (
    (await (
      await bff.api()
    ).get("/api/v1/staff/inventory/warehouses", { init: NO_STORE })) ?? []
  );
}
