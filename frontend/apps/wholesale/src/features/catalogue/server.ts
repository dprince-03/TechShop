import "server-only";

import { cache } from "react";

import {
  ApiError,
  categoryTree,
  toCard,
  type PriceTier,
  type Product,
  type Schema,
  type StoreCategory,
} from "@techshop/api-client";

import { bff } from "@/lib/bff";

// The wholesale site sells TechShop's own stock only: every catalogue read asks for the
// wholesale channel, which holds first-party offers and prices (docs/plan.md 2026-12-10).
const CHANNEL = "wholesale";
const NO_STORE = { cache: "no-store" } as const;

/** Product categories (cars are listings, sold on the market only); empty when the API is down. */
export const getCategories = cache(async (): Promise<StoreCategory[]> => {
  try {
    const rows = await bff
      .publicApi()
      .get("/api/v1/categories", { init: { next: { revalidate: 300 } } });
    return categoryTree(rows ?? []).filter((c) => c.kind !== "vehicle");
  } catch {
    return [];
  }
});

export async function getCategory(slug: string) {
  return (await getCategories()).find((c) => c.slug === slug);
}

export type Listing = { items: Product[]; total: number; nextCursor?: string };

/** One page of TechShop products, optionally in one category. */
export async function listProducts(opts: {
  category?: string;
  sort?: "best_selling" | "price_asc" | "price_desc";
  limit?: number;
  cursor?: string;
}): Promise<Listing> {
  const r = await bff.publicApi().get("/api/v1/search", {
    query: {
      channel: CHANNEL,
      category: opts.category,
      sort: opts.sort,
      limit: opts.limit ?? 24,
      cursor: opts.cursor,
    },
    init: NO_STORE,
  });
  return {
    items: (r.items ?? []).map((p) => toCard(p, opts.category)),
    total: r.total ?? 0,
    nextCursor: r.page?.nextCursor ?? undefined,
  };
}

export type Detail = Schema<"ProductDetail">;
export type Offer = Schema<"Offer">;

/**
 * The product and TechShop's own offer for it, or null when the product doesn't exist or
 * TechShop doesn't sell it (other sellers' offers belong on the market).
 */
export async function getProduct(
  slug: string,
): Promise<{ product: Detail; offer: Offer } | null> {
  try {
    const product = await bff.publicApi().get("/api/v1/products/{slug}", {
      path: { slug },
      init: NO_STORE,
    });
    const offer = (product.offers ?? []).find(
      (o) => o.sellerType === "first_party",
    );
    return offer ? { product, offer } : null;
  } catch (e) {
    if (e instanceof ApiError && e.status === 404) return null;
    throw e;
  }
}

/**
 * Quantity breaks the signed-in person may see: only members of a verified business get any.
 * Returns null when signed out, so pages can invite people to open an account.
 */
export async function tradePrices(
  listingIds: string[],
): Promise<{ tradeBuyer: boolean; tiers: Map<string, PriceTier[]> } | null> {
  if (!listingIds.length || !(await bff.getSession())) return null;
  try {
    const r = await (
      await bff.api()
    ).get("/api/v1/trade-prices", {
      // One comma-separated value: the API reads the list unexploded.
      query: { listings: [listingIds.join(",")] },
      init: NO_STORE,
    });
    const tiers = new Map<string, PriceTier[]>();
    for (const t of r.tiers ?? []) {
      const list = tiers.get(t.listingId) ?? [];
      list.push({
        minQuantity: t.minQuantity,
        unitPrice: { amount: t.unitPriceKobo, currency: "NGN" },
      });
      tiers.set(t.listingId, list);
    }
    return { tradeBuyer: r.tradeBuyer, tiers };
  } catch {
    // A failed lookup only hides the tier table; retail prices still show.
    return null;
  }
}
