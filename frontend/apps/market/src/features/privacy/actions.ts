"use server";

import { refresh } from "next/cache";

import { bff } from "@/lib/bff";

import { POLICY_VERSION, rememberChoices, type Choices } from "./server";
import { track } from "./track";

export type ChoicesResult = { ok: true } | { ok: false; message: string };

const UUID = /^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$/i;

/**
 * Saves the shopper's privacy choices: one consent record per purpose at the API (as the
 * signed-in customer when there is one, and for this browser's anonymous id), then the cookie.
 */
export async function saveChoices(c: Choices): Promise<ChoicesResult> {
  const choices = {
    analytics: c.analytics === true,
    // Personal suggestions are built from what you view, so they need analytics too.
    personalisation: c.analytics === true && c.personalisation === true,
  };
  try {
    const anon = await rememberChoices(choices);
    const api = await bff.api({ refresh: true });
    for (const purpose of ["analytics", "personalisation"] as const) {
      await api.post("/api/v1/consents", {
        body: {
          anonymousId: anon,
          purpose,
          granted: choices[purpose],
          policyVersion: POLICY_VERSION,
          source: "web",
        },
      });
    }
    refresh();
    return { ok: true };
  } catch {
    return {
      ok: false,
      message: "We couldn’t save your choices. Please try again.",
    };
  }
}

/** Records a product view (called once per product page visit). */
export async function trackView(productId: string): Promise<void> {
  if (UUID.test(productId)) await track([{ type: "product_view", productId }]);
}
