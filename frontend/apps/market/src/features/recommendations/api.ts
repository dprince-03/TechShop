import "server-only";

import type { Product } from "@techshop/api-client";

import { toCard } from "@/features/catalogue/mappers";
import { bff } from "@/lib/bff";

type Surface = "trending" | "pdp_similar" | "pdp_bundle";

/**
 * One recommendation shelf as product cards. The API always answers with something sensible
 * (its own rules when the recommender is down), so a failure here just hides the shelf.
 */
export async function shelf(
  surface: Surface,
  opts: {
    product?: string;
    category?: string;
    limit?: number;
    art?: string;
  } = {},
): Promise<Product[]> {
  try {
    const r = await bff.publicApi().get("/api/v1/recommendations", {
      query: {
        surface,
        product: opts.product,
        category: opts.category,
        limit: opts.limit ?? 8,
      },
      init: { next: { revalidate: 300 } },
    });
    return (r.items ?? []).map((p) => toCard(p, opts.art));
  } catch {
    return [];
  }
}

/**
 * "Picked for you": personal only for a signed-in shopper who allowed suggestions; the API
 * decides and says so. Never cached, because it differs per person. Empty when not personal,
 * so the page shows its usual trending band instead.
 */
export async function forYou(art?: string): Promise<Product[]> {
  try {
    if (!(await bff.getSession())) return [];
    const api = await bff.api();
    const r = await api.get("/api/v1/recommendations", {
      query: { surface: "home_for_you", limit: 8 },
      init: { cache: "no-store" },
    });
    return r.personal ? (r.items ?? []).map((p) => toCard(p, art)) : [];
  } catch {
    return [];
  }
}
