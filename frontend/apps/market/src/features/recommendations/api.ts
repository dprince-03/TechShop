import "server-only";

import type { Product } from "@techshop/api-client";

import { toCard } from "@/features/catalogue/mappers";
import { bff } from "@/lib/bff";

export type Surface =
  "home_for_you" | "trending" | "pdp_similar" | "pdp_bundle";

/** One shelf: its cards, and the request id its impression and click events carry. */
export type RecShelf = {
  surface: Surface;
  requestId?: string;
  strategy?: string;
  items: Product[];
};

const empty = (surface: Surface): RecShelf => ({ surface, items: [] });

/** Props for <TrackShelf>: what this shelf showed, in order. */
export const shelfIds = (s: RecShelf) => ({
  surface: s.surface,
  requestId: s.requestId,
  strategy: s.strategy,
  productIds: s.items.map((p) => p.id),
});

/**
 * A product link from a shelf. It carries the shelf's request id and the card's place, so the
 * product page can record that the shopper opened it from this shelf (for the ranker).
 */
export function recHref(s: RecShelf, slug: string, position: number): string {
  if (!s.requestId) return `/p/${slug}`;
  const q = new URLSearchParams({
    rec: s.requestId,
    from: s.surface,
    pos: String(position),
  });
  return `/p/${slug}?${q}`;
}

/**
 * One recommendation shelf as product cards. The API always answers with something sensible
 * (its own rules when the recommender is down), so a failure here just hides the shelf.
 */
export async function shelf(
  surface: Exclude<Surface, "home_for_you">,
  opts: {
    product?: string;
    category?: string;
    limit?: number;
    art?: string;
  } = {},
): Promise<RecShelf> {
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
    return {
      surface,
      requestId: r.requestId,
      strategy: r.strategy,
      items: (r.items ?? []).map((p) => toCard(p, opts.art)),
    };
  } catch {
    return empty(surface);
  }
}

/**
 * "Picked for you": personal only for a signed-in shopper who allowed suggestions; the API
 * decides and says so. Never cached, because it differs per person. Empty when not personal,
 * so the page shows its usual trending band instead.
 */
export async function forYou(art?: string): Promise<RecShelf> {
  try {
    if (!(await bff.getSession())) return empty("home_for_you");
    const api = await bff.api();
    const r = await api.get("/api/v1/recommendations", {
      query: { surface: "home_for_you", limit: 8 },
      init: { cache: "no-store" },
    });
    if (!r.personal) return empty("home_for_you");
    return {
      surface: "home_for_you",
      requestId: r.requestId,
      strategy: r.strategy,
      items: (r.items ?? []).map((p) => toCard(p, art)),
    };
  } catch {
    return empty("home_for_you");
  }
}
