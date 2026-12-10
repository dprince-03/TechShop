import "server-only";

import { ApiError } from "@techshop/api-client";

import { bff } from "@/lib/bff";

import type { CarQuery } from "./query";

const kobo = (naira?: string) => (naira ? Number(naira) * 100 : undefined);

/** One page of cars for sale. Throws when the API can't be reached. */
export async function listCars(q: CarQuery) {
  return bff.publicApi().get("/api/v1/cars", {
    query: {
      make: q.make,
      condition: q.condition,
      bodyType: q.bodyType,
      transmission: q.transmission,
      minPrice: kobo(q.min),
      maxPrice: kobo(q.max),
      sort: q.sort,
      page: q.page,
    },
    init: { cache: "no-store" },
  });
}

/** A car's page, or null when there's no such car (or it isn't for sale). */
export async function getCar(slug: string) {
  try {
    return await bff.publicApi().get("/api/v1/cars/{slug}", {
      path: { slug },
      init: { cache: "no-store" },
    });
  } catch (e) {
    if (e instanceof ApiError && e.status === 404) return null;
    throw e;
  }
}

/** A few cars for the home page; empty when the API is down (the page still renders). */
export async function latestCars(limit = 4) {
  try {
    const r = await listCars({ sort: "newest", page: 1 });
    return (r.items ?? []).slice(0, limit);
  } catch {
    return [];
  }
}
