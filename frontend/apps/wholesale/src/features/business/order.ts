import "server-only";

import { normaliseNigerianPhone, type Schema } from "@techshop/api-client";
import type { ActionState } from "@techshop/bff";

import { text, UUID } from "@/lib/actions";
import { bff } from "@/lib/bff";

import { safePaymentUrl } from "./payment";

// Shared by the two ways a business places an order: accepting a quote and checking out the cart.

const STATE = /^[A-Z]{2}$/;
const PROVIDERS = ["paystack", "moniepoint", "opay"] as const;
export type Provider = (typeof PROVIDERS)[number] | "credit";

/** What a payment step hands back when there's no hosted page to go to (bank transfer, approval). */
export type PayState = ActionState & {
  transfer?: {
    bankName?: string;
    accountNumber?: string;
    amountKobo?: number;
    expiresAt?: string;
  };
  orderNumber?: string;
};

/** The chosen payment method; "credit" only where the caller allows paying on account. */
export function providerFrom(
  form: FormData,
  allowCredit: boolean,
): Provider | undefined {
  const p = form.get("provider");
  if (p === "credit") return allowCredit ? "credit" : undefined;
  return PROVIDERS.find((x) => x === p);
}

type Api = Awaited<ReturnType<typeof bff.api>>;

/**
 * The delivery address id: a saved one, or a new one created from the form's fields.
 * Returns field errors instead when the new address is incomplete.
 */
export async function deliveryAddress(
  api: Api,
  form: FormData,
): Promise<{ id: string } | { error: PayState }> {
  const chosen = text(form, "addressId", 36);
  if (chosen !== "new")
    return UUID.test(chosen)
      ? { id: chosen }
      : { error: { ok: false, message: "Choose where to deliver." } };
  const errors: Record<string, string> = {};
  const phone = normaliseNigerianPhone(text(form, "phone", 20));
  const stateCode = text(form, "stateCode", 2).toUpperCase();
  if (text(form, "recipientName", 120).length < 2)
    errors.recipientName = "Who receives the goods";
  if (!phone) errors.phone = "Enter a Nigerian phone number";
  if (text(form, "line1", 200).length < 3)
    errors.line1 = "Enter the street address";
  if (text(form, "city", 80).length < 2) errors.city = "Enter the city";
  if (!STATE.test(stateCode)) errors.stateCode = "Choose a state";
  if (Object.keys(errors).length)
    return {
      error: { ok: false, message: "Check the delivery address.", errors },
    };
  const a = await api.post("/api/v1/me/addresses", {
    body: {
      recipientName: text(form, "recipientName", 120),
      phone: phone!,
      line1: text(form, "line1", 200),
      city: text(form, "city", 80),
      stateCode,
    },
  });
  return { id: a.id };
}

/** Where a placed order goes next: the provider's page, or a message (approval, account, transfer). */
export function paymentOutcome(
  placed: Schema<"Placed">,
  how: Provider,
): { url?: string; state: PayState } {
  const p = placed.payment;
  const n = placed.orderNumber;
  if (p?.status === "awaiting_approval")
    return {
      state: {
        ok: true,
        orderNumber: n,
        message: `Order ${n} is above your limit and is waiting for an approver.`,
      },
    };
  if (how === "credit" || p?.status === "succeeded")
    return {
      state: {
        ok: true,
        orderNumber: n,
        message:
          how === "credit"
            ? `Order ${n} placed on account. Your invoice follows when it ships.`
            : `Order ${n} placed and paid.`,
      },
    };
  return {
    url: safePaymentUrl(p?.checkoutUrl, bff.config().apiUrl),
    state: {
      ok: true,
      orderNumber: n,
      transfer: p?.transfer,
      message: p?.message ?? `Order ${n} placed. Pay into the account below.`,
    },
  };
}
