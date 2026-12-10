"use client";

import Link from "next/link";
import { useState, useTransition } from "react";

import { formatKobo } from "@techshop/api-client";
import { QuantityStepper } from "@techshop/ui/components";

import { removeLine, setQuantity, type CartActionResult } from "../actions";
import { MAX_LINE_QUANTITY } from "../limits";

import styles from "./CartLines.module.css";

/** Plain words for the API's per-line problem codes. */
const PROBLEMS: Record<string, string> = {
  unavailable: "No longer available. Remove it to check out.",
  sold_out: "Sold out. Remove it to check out.",
  not_enough_stock:
    "Not enough stock for this quantity. Lower it to check out.",
  min_quantity: "Below the minimum order quantity. Raise it to check out.",
  not_on_wholesale:
    "Sold by another seller on the TechShop marketplace, not here. Remove it to check out.",
};
const problemText = (code: string) =>
  PROBLEMS[code] ?? "Can’t be bought as it is. Remove it to check out.";

export type CartLine = {
  id: string;
  slug: string;
  name: string;
  variant?: string;
  quantity: number;
  unitKobo: number;
  totalKobo: number;
  priceSource?: string;
  problem?: string;
};

/** Cart lines with quantity and remove; the server recalculates prices after every change. */
export function CartLines({ lines }: { lines: CartLine[] }) {
  const [result, setResult] = useState<CartActionResult | null>(null);
  const [pending, start] = useTransition();
  const run = (p: Promise<CartActionResult>) =>
    start(async () => setResult(await p));

  return (
    <div className="stack">
      <ul role="list" className="stack" aria-busy={pending}>
        {lines.map((l) => (
          <li key={l.id} className="card stack stack--sm">
            <div className="cluster cluster--between">
              <div className="stack stack--sm">
                <Link href={`/p/${l.slug}`} className="link--subtle">
                  <strong>{l.name}</strong>
                </Link>
                {l.variant ? (
                  <span className="text-sm text-muted">{l.variant}</span>
                ) : null}
                <span className="text-sm tabular-nums">
                  {formatKobo(l.unitKobo)} each
                  {l.priceSource === "tier" ? " (trade price)" : ""}
                </span>
              </div>
              <strong className="tabular-nums">
                {formatKobo(l.totalKobo)}
              </strong>
            </div>
            {l.problem ? (
              <p className={styles.problem}>{problemText(l.problem)}</p>
            ) : null}
            <div className="cluster cluster--between">
              <QuantityStepper
                value={l.quantity}
                min={1}
                max={MAX_LINE_QUANTITY}
                label={`Quantity of ${l.name}`}
                labelHidden
                onChange={(q) => run(setQuantity(l.id, q))}
              />
              <button
                type="button"
                className="btn btn--ghost btn--sm"
                disabled={pending}
                onClick={() => run(removeLine(l.id))}
              >
                Remove
              </button>
            </div>
          </li>
        ))}
      </ul>
      <p role="status" aria-live="polite" className="text-sm">
        {result && !result.ok ? result.message : ""}
      </p>
    </div>
  );
}
