"use server";

import { refresh } from "next/cache";

import { bff } from "@/lib/bff";

import { POLICY_VERSION, rememberChoices, type Choices } from "./server";
import {
  SURFACES,
  shelfClick,
  type ShelfClick,
} from "@/features/recommendations/click";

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

/**
 * Records a product view (called once per product page visit), and the click when the shopper
 * opened it from a recommendation shelf.
 */
export async function trackView(
  productId: string,
  from?: ShelfClick,
): Promise<void> {
  if (!UUID.test(productId)) return;
  const click = from ? shelfClick({ ...linkParams(from) }) : undefined;
  await track([
    { type: "product_view", productId },
    ...(click
      ? [
          {
            type: "rec_click" as const,
            productId,
            surface: click.surface,
            recRequestId: click.requestId,
            position: click.position,
          },
        ]
      : []),
  ]);
}

/** Records which products a recommendation shelf showed, in order (once per shelf render). */
export async function trackShelf(
  surface: string,
  requestId: string,
  strategy: string,
  productIds: string[],
): Promise<void> {
  const s = SURFACES.find((x) => x === surface);
  if (!s || !UUID.test(requestId) || !/^[a-z]{1,20}$/.test(strategy)) return;
  const ids = productIds.slice(0, 12);
  if (ids.length === 0 || !ids.every((id) => UUID.test(id))) return;
  await track(
    ids.map((productId, position) => ({
      type: "rec_impression" as const,
      productId,
      surface: s,
      recRequestId: requestId,
      strategy,
      position,
    })),
  );
}

// Server Actions get their arguments from the client, so the click is re-checked here.
const linkParams = (c: ShelfClick) => ({
  rec: c.requestId,
  from: c.surface,
  pos: String(c.position),
});
