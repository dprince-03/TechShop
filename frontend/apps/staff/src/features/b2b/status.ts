import type { Tone } from "@techshop/ui/components";

/** Colour of a B2B status dot (always shown with its words). */
export const statusTone = (s?: string): Tone =>
  (
    ({
      active: "success",
      approved: "success",
      paid: "success",
      accepted: "success",
      sent: "info",
      drafting: "info",
      proposed: "info",
      applied: "info",
      requested: "info",
      issued: "info",
      pending_verification: "warning",
      partially_paid: "warning",
      on_hold: "warning",
      overdue: "danger",
      suspended: "danger",
      rejected: "danger",
      declined: "neutral",
      expired: "neutral",
      closed: "neutral",
      void: "neutral",
    }) as Record<string, Tone>
  )[s ?? ""] ?? "neutral";
