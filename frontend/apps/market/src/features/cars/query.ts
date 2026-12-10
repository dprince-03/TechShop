import type { Query } from "@techshop/api-client";

import {
  bodyTypeLabel,
  conditionLabel,
  sortOptions,
  transmissionLabel,
} from "./labels";

type Api = Query<"cars">;

/** Car filters as they appear in the URL (a GET form writes them; works without JS). */
export type CarQuery = {
  make?: string;
  condition?: Api["condition"];
  bodyType?: Api["bodyType"];
  transmission?: Api["transmission"];
  /** Naira, whole numbers. */
  min?: string;
  max?: string;
  sort: NonNullable<Api["sort"]>;
  page: number;
};

/** Keeps a URL value only when it's one of the known options. */
const pick = <T extends string>(map: Record<string, string>, v?: string) =>
  v && v in map ? (v as T) : undefined;

type Params = Record<string, string | string[] | undefined>;

const one = (v: string | string[] | undefined, max = 40) =>
  (Array.isArray(v) ? v[0] : v)?.trim().slice(0, max) || undefined;

const naira = (v?: string) => (v && /^\d{1,10}$/.test(v) ? v : undefined);

export function parseCarQuery(p: Params): CarQuery {
  const sort = sortOptions.find((o) => o.value === one(p.sort))?.value;
  const page = Number.parseInt(one(p.page) ?? "1", 10);
  return {
    make: one(p.make),
    condition: pick(conditionLabel, one(p.condition)),
    bodyType: pick(bodyTypeLabel, one(p.bodyType)),
    transmission: pick(transmissionLabel, one(p.transmission)),
    min: naira(one(p.min)),
    max: naira(one(p.max)),
    sort: sort ?? "newest",
    page: Number.isInteger(page) && page > 0 && page < 1000 ? page : 1,
  };
}

/** The listing URL for a query (used for paging and "clear"). */
export function carsHref(base: string, q: Partial<CarQuery>): string {
  const s = new URLSearchParams();
  for (const [k, v] of Object.entries(q))
    if (
      v !== undefined &&
      v !== "" &&
      !(k === "sort" && v === "newest") &&
      !(k === "page" && v === 1)
    )
      s.set(k, String(v));
  const qs = s.toString();
  return qs ? `${base}?${qs}` : base;
}

export const activeCount = (q: CarQuery) =>
  [q.make, q.condition, q.bodyType, q.transmission, q.min, q.max].filter(
    Boolean,
  ).length;
