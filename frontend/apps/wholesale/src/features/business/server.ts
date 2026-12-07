import "server-only";

import { notFound } from "next/navigation";

import { ApiError } from "@techshop/api-client";

import { bff } from "@/lib/bff";

const NO_STORE = { cache: "no-store" } as const;
const UUID = /^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$/i;

/** 404 for unknown or someone else's records (the API answers 403/404/422 alike). */
const orNotFound = <T>(p: Promise<T>): Promise<T> =>
  p.catch((e) => {
    if (e instanceof ApiError && [403, 404, 422].includes(e.status)) notFound();
    throw e;
  });

export async function myBusinesses() {
  return (
    (await (
      await bff.api()
    ).get("/api/v1/me/businesses", { init: NO_STORE })) ?? []
  );
}

/** The business named in the URL, with the signed-in person's role in it. */
export async function business(id: string) {
  if (!UUID.test(id)) notFound();
  return orNotFound(
    (await bff.api()).get("/api/v1/business/{businessId}", {
      path: { businessId: id },
      init: NO_STORE,
    }),
  );
}

export async function credit(id: string) {
  return (await bff.api()).get("/api/v1/business/{businessId}/credit", {
    path: { businessId: id },
    init: NO_STORE,
  });
}

export async function quotes(id: string) {
  return (
    (await (
      await bff.api()
    ).get("/api/v1/business/{businessId}/quotes", {
      path: { businessId: id },
      init: NO_STORE,
    })) ?? []
  );
}

export async function quote(id: string, number: string) {
  return orNotFound(
    (await bff.api()).get("/api/v1/business/{businessId}/quotes/{number}", {
      path: { businessId: id, number },
      init: NO_STORE,
    }),
  );
}

export async function invoices(id: string, status?: "open") {
  return (
    (await (
      await bff.api()
    ).get("/api/v1/business/{businessId}/invoices", {
      path: { businessId: id },
      query: { status },
      init: NO_STORE,
    })) ?? []
  );
}

export async function invoice(id: string, number: string) {
  return orNotFound(
    (await bff.api()).get("/api/v1/business/{businessId}/invoices/{number}", {
      path: { businessId: id, number },
      init: NO_STORE,
    }),
  );
}

export async function receipts(id: string) {
  return (
    (await (
      await bff.api()
    ).get("/api/v1/business/{businessId}/receipts", {
      path: { businessId: id },
      init: NO_STORE,
    })) ?? []
  );
}

export async function transferAccount(id: string) {
  return (await bff.api()).get(
    "/api/v1/business/{businessId}/transfer-account",
    { path: { businessId: id }, init: NO_STORE },
  );
}

export async function approvals(id: string, status?: "pending") {
  return (
    (await (
      await bff.api()
    ).get("/api/v1/business/{businessId}/approvals", {
      path: { businessId: id },
      query: { status },
      init: NO_STORE,
    })) ?? []
  );
}

export async function team(id: string) {
  return (await bff.api()).get("/api/v1/business/{businessId}/team", {
    path: { businessId: id },
    init: NO_STORE,
  });
}

export async function addresses() {
  return (
    (await (await bff.api()).get("/api/v1/me/addresses", { init: NO_STORE })) ??
    []
  );
}

/** Nigerian states (code and name) from the API, cached for a day. */
export async function states(): Promise<{ code: string; name: string }[]> {
  try {
    return (
      (await bff
        .publicApi()
        .get("/api/v1/states", { init: { next: { revalidate: 86_400 } } })) ??
      []
    ).map((s) => ({ code: s.code, name: s.name }));
  } catch {
    return [];
  }
}
