import type { Tone } from "@techshop/ui/components";

/** Colour of a purchase order's status dot (always shown with its words). */
export const poTone = (s?: string): Tone =>
  (
    ({
      draft: "neutral",
      awaiting_approval: "warning",
      sent: "info",
      partially_received: "info",
      received: "success",
      cancelled: "neutral",
    }) as Record<string, Tone>
  )[s ?? ""] ?? "neutral";
