import "server-only";

import type { Schema } from "@techshop/api-client";

import { bff } from "@/lib/bff";

export type Cart = Schema<"CartView">;

/**
 * The signed-in person's wholesale cart (separate from their market cart), or null when
 * signed out or the API can't be reached. Guest carts only exist on the market.
 */
export async function getCart(): Promise<Cart | null> {
  if (!(await bff.getSession())) return null;
  try {
    return await (
      await bff.api()
    ).get("/api/v1/cart", { init: { cache: "no-store" } });
  } catch {
    return null;
  }
}

export const itemCount = (cart: Cart | null) =>
  (cart?.lines ?? []).reduce((n, l) => n + l.quantity, 0);
