"use server";

import { refresh } from "next/cache";

import { ApiError } from "@techshop/api-client";

import { UUID } from "@/lib/actions";
import { bff } from "@/lib/bff";

import { MAX_LINE_QUANTITY } from "./limits";
import { itemCount, type Cart } from "./server";

export type CartActionResult =
  | { ok: true; count: number; message: string }
  | { ok: false; message: string; signIn?: boolean };

const validQuantity = (q: number, min = 1) =>
  Number.isInteger(q) && q >= min && q <= MAX_LINE_QUANTITY;

function failure(e: unknown, fallback: string): CartActionResult {
  if (e instanceof ApiError) {
    if (e.status === 401)
      return { ok: false, signIn: true, message: "Sign in to use the cart." };
    if (e.code === "out_of_stock" || e.code === "quantity_too_large")
      return {
        ok: false,
        message: "There isn’t enough stock for that quantity.",
      };
    if (e.status === 422) return { ok: false, message: e.detail ?? fallback };
    if (e.isUnavailable)
      return {
        ok: false,
        message: "We couldn’t reach the shop. Please try again.",
      };
  }
  return { ok: false, message: fallback };
}

/** Runs a cart change as the signed-in person and returns the new item count. */
async function change(
  run: (api: Awaited<ReturnType<typeof bff.api>>) => Promise<Cart>,
  success: string,
  fallback: string,
): Promise<CartActionResult> {
  if (!(await bff.getSession({ refresh: true })))
    return { ok: false, signIn: true, message: "Sign in to use the cart." };
  try {
    const cart = await run(await bff.api());
    refresh();
    return { ok: true, count: itemCount(cart), message: success };
  } catch (e) {
    return failure(e, fallback);
  }
}

export async function addToCart(
  listingId: string,
  quantity: number,
): Promise<CartActionResult> {
  if (!UUID.test(listingId) || !validQuantity(quantity))
    return {
      ok: false,
      message: `Choose between 1 and ${MAX_LINE_QUANTITY}. For more, request a quote.`,
    };
  return change(
    (api) => api.post("/api/v1/cart/items", { body: { listingId, quantity } }),
    "Added to your cart.",
    "We couldn’t add that to your cart.",
  );
}

export async function setQuantity(
  itemId: string,
  quantity: number,
): Promise<CartActionResult> {
  if (!UUID.test(itemId) || !validQuantity(quantity, 0))
    return { ok: false, message: `Choose between 1 and ${MAX_LINE_QUANTITY}.` };
  return change(
    (api) =>
      api.patch("/api/v1/cart/items/{id}", {
        path: { id: itemId },
        body: { quantity },
      }),
    "Cart updated.",
    "We couldn’t update your cart.",
  );
}

export async function removeLine(itemId: string): Promise<CartActionResult> {
  if (!UUID.test(itemId)) return { ok: false, message: "Unknown item." };
  return change(
    (api) => api.delete("/api/v1/cart/items/{id}", { path: { id: itemId } }),
    "Removed from your cart.",
    "We couldn’t remove that item.",
  );
}
