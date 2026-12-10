import "server-only";

import type { Query } from "@techshop/api-client";

import { bff } from "@/lib/bff";

const NO_STORE = { cache: "no-store" } as const;

const CAR_STATUSES = [
  "draft",
  "active",
  "reserved",
  "sold",
  "withdrawn",
] as const;
const VIEWING_STATUSES = [
  "requested",
  "confirmed",
  "completed",
  "no_show",
  "cancelled",
] as const;
const FINANCING_STATUSES = ["new", "contacted", "referred", "closed"] as const;

const pick = <T extends string>(list: readonly T[], v?: string) =>
  list.find((s) => s === v);

export async function listCars(status?: string, q?: string) {
  return (
    (await (
      await bff.api()
    ).get("/api/v1/staff/cars", {
      query: {
        status: pick(CAR_STATUSES, status) as Query<"staffCars">["status"],
        q: q?.slice(0, 60) || undefined,
      },
      init: NO_STORE,
    })) ?? []
  );
}

export async function getCar(id: string) {
  return (await bff.api()).get("/api/v1/staff/cars/{id}", {
    path: { id },
    init: NO_STORE,
  });
}

export async function listSellers() {
  return (
    (await (
      await bff.api()
    ).get("/api/v1/staff/cars/sellers", { init: NO_STORE })) ?? []
  );
}

export async function listViewings(status?: string, carId?: string) {
  return (
    (await (
      await bff.api()
    ).get("/api/v1/staff/cars/viewings", {
      query: { status: pick(VIEWING_STATUSES, status), carId },
      init: NO_STORE,
    })) ?? []
  );
}

export async function listFinancing(status?: string) {
  return (
    (await (
      await bff.api()
    ).get("/api/v1/staff/cars/financing", {
      query: { status: pick(FINANCING_STATUSES, status) },
      init: NO_STORE,
    })) ?? []
  );
}
