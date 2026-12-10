import type { Surface } from "./api";

/** A product opened from a recommendation shelf (read from the link's query string). */
export type ShelfClick = {
  surface: Surface;
  requestId: string;
  position: number;
};

export const SURFACES: readonly Surface[] = [
  "home_for_you",
  "trending",
  "pdp_similar",
  "pdp_bundle",
];
const UUID = /^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$/i;
const MAX_POSITION = 11; // shelves hold at most 12 cards

const one = (v: string | string[] | undefined) => (Array.isArray(v) ? v[0] : v);

/** The shelf a product was opened from, or undefined when the link didn't come from one. */
export function shelfClick(
  sp: Record<string, string | string[] | undefined>,
): ShelfClick | undefined {
  const rec = one(sp.rec);
  const from = one(sp.from);
  const pos = Number(one(sp.pos));
  const surface = SURFACES.find((s) => s === from);
  if (!rec || !UUID.test(rec) || !surface) return undefined;
  if (!Number.isInteger(pos) || pos < 0 || pos > MAX_POSITION) return undefined;
  return { surface, requestId: rec, position: pos };
}
