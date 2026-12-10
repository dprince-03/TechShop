import "server-only";

import { bff } from "@/lib/bff";

import { anonymousId, readChoices } from "./server";

type TrackedEvent = {
  type:
    | "product_view"
    | "add_to_cart"
    | "save"
    | "begin_checkout"
    | "rec_impression"
    | "rec_click";
  productId?: string;
  listingId?: string;
  /** Shelf events: which shelf, which response, and the card's place on it. */
  surface?: string;
  recRequestId?: string;
  strategy?: string;
  position?: number;
};

/**
 * Records behaviour events for recommendations, only with analytics consent on this browser
 * (the API checks consent again and drops anything without it). Never throws: tracking must
 * not break shopping.
 */
export async function track(events: TrackedEvent[]): Promise<void> {
  try {
    const [choices, anon] = await Promise.all([readChoices(), anonymousId()]);
    if (!choices?.analytics || !anon || events.length === 0) return;
    const api = await bff.api();
    const occurredAt = new Date().toISOString();
    await api.post("/api/v1/events", {
      body: {
        anonymousId: anon,
        app: "market",
        events: events.map((e) => ({ ...e, occurredAt })),
      },
    });
  } catch {
    // ignored on purpose
  }
}
