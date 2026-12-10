"use server";

import { redirect } from "next/navigation";
import { refresh } from "next/cache";

import { formatKobo } from "@techshop/api-client";
import { failure } from "@techshop/bff";

import {
  deliveryAddress,
  paymentOutcome,
  providerFrom,
  type PayState,
} from "@/features/business/order";
import { currentBuyer } from "@/features/catalogue/buyer";
import { text, UUID } from "@/lib/actions";
import { bff } from "@/lib/bff";

/** A checkout attempt; `confirm` asks the buyer to accept a total that changed with delivery. */
export type CheckoutState = PayState & {
  confirm?: { priceHash: string; totalKobo: number };
  addressId?: string;
};

/**
 * Places the wholesale cart: for a business (trade prices, approval limits, credit) or, for
 * someone without one, as a personal order at retail. The total is repriced for the chosen
 * address; if it differs from what the buyer saw, they confirm the new total first.
 */
export async function placeCartOrder(
  _prev: CheckoutState,
  form: FormData,
): Promise<CheckoutState> {
  const businessId = text(form, "businessId", 36);
  if (businessId && !UUID.test(businessId))
    return { ok: false, message: "Choose who the order is for." };
  const how = providerFrom(form, Boolean(businessId));
  if (!how) return { ok: false, message: "Choose how you’ll pay." };
  const key = text(form, "key", 36);
  if (!UUID.test(key))
    return { ok: false, message: "Reload the page and try again." };
  if (!(await bff.getSession({ refresh: true })))
    return { ok: false, message: "Your session ended. Sign in again." };
  // Members of a verified business order for it (the API enforces this too); say so before
  // asking them to confirm a delivery total.
  if (!businessId && (await currentBuyer()).kind === "business")
    return {
      ok: false,
      message:
        "Choose your business: trade orders are placed for the business.",
    };
  const api = await bff.api();
  let outcome: ReturnType<typeof paymentOutcome>;
  try {
    const address = await deliveryAddress(api, form);
    if ("error" in address) return address.error;
    if (form.get("addressId") === "new") refresh(); // the new address joins the saved list
    const preview = await api.post("/api/v1/checkout/preview", {
      body: { addressId: address.id },
    });
    if (!preview.purchasable)
      return {
        ok: false,
        addressId: address.id,
        message: `Your cart needs attention: ${(preview.problems ?? []).join("; ")}.`,
      };
    const shown = Number(form.get("shownTotal"));
    if (
      preview.totalKobo !== shown &&
      text(form, "confirmHash", 64) !== preview.priceHash
    )
      return {
        ok: false,
        addressId: address.id,
        confirm: { priceHash: preview.priceHash, totalKobo: preview.totalKobo },
        message: `With delivery to that address your total is ${formatKobo(preview.totalKobo)}. Place the order again to confirm.`,
      };
    const body = { addressId: address.id, priceHash: preview.priceHash };
    // providerFrom only allows "credit" (pay on account) for business orders.
    const placed = businessId
      ? await api.post("/api/v1/business/{businessId}/orders", {
          path: { businessId },
          idempotencyKey: key,
          body: { ...body, provider: how },
        })
      : await api.post("/api/v1/orders", {
          idempotencyKey: key,
          body: { ...body, provider: how === "credit" ? "paystack" : how },
        });
    outcome = paymentOutcome(placed, how);
  } catch (e) {
    return failure(e);
  }
  refresh();
  if (outcome.url) redirect(outcome.url);
  return outcome.state;
}
