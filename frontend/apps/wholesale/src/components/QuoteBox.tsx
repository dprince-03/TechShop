"use client";

import Link from "next/link";
import { useState, useTransition } from "react";

import { formatMoney, type Money, type PriceTier } from "@techshop/api-client";
import { QuantityStepper } from "@techshop/ui/components";

import { addToCart, type CartActionResult } from "@/features/cart/actions";
import { MAX_LINE_QUANTITY } from "@/features/cart/limits";

import styles from "./QuoteBox.module.css";

type Props = {
  slug: string;
  name: string;
  listingId: string;
  retail: Money;
  /** Quantity breaks; only verified business buyers get them. */
  tiers?: PriceTier[];
  inStock: boolean;
};

/** Unit price for a quantity: the best tier reached, otherwise retail. Checkout reprices. */
function unitPrice(
  quantity: number,
  retail: Money,
  tiers?: PriceTier[],
): { price: Money; tier?: PriceTier } {
  const tier = [...(tiers ?? [])]
    .reverse()
    .find((t) => quantity >= t.minQuantity);
  return tier ? { price: tier.unitPrice, tier } : { price: retail };
}

/** Quantity, live unit price and total, add to cart; bigger orders go to a quote. */
export function QuoteBox({
  slug,
  name,
  listingId,
  retail,
  tiers,
  inStock,
}: Props) {
  const [quantity, setQuantity] = useState(1);
  const [result, setResult] = useState<CartActionResult | null>(null);
  const [pending, start] = useTransition();
  const { price, tier } = unitPrice(quantity, retail, tiers);
  const total: Money = { ...price, amount: price.amount * quantity };
  const next = tiers?.find((t) => t.minQuantity > quantity);

  const add = () =>
    start(async () => setResult(await addToCart(listingId, quantity)));

  return (
    <div className={styles.box}>
      <QuantityStepper
        value={quantity}
        onChange={setQuantity}
        max={MAX_LINE_QUANTITY}
        label={`Quantity of ${name}`}
      />
      <dl className={styles.rows}>
        <div className={styles.row}>
          <dt>Unit price</dt>
          <dd>
            {formatMoney(price)}{" "}
            <span className="text-xs text-muted">
              {tier ? "trade" : "retail"}
            </span>
          </dd>
        </div>
        <div className={`${styles.row} ${styles.total}`}>
          <dt>Total</dt>
          <dd>{formatMoney(total)}</dd>
        </div>
      </dl>
      <p className="text-xs text-muted" aria-live="polite">
        {next
          ? `Order ${next.minQuantity} or more to pay ${formatMoney(next.unitPrice)} each.`
          : tier
            ? "You’re at the best trade price."
            : ""}
      </p>
      <div className={styles.actions}>
        <button
          type="button"
          className="btn btn--primary btn--lg"
          onClick={add}
          disabled={pending || !inStock}
        >
          {pending ? "Adding…" : inStock ? "Add to cart" : "Out of stock"}
        </button>
        <Link href="/quote" className="btn btn--secondary btn--lg">
          Request a quote
        </Link>
      </div>
      <p className="text-xs text-muted">
        Need more than {MAX_LINE_QUANTITY}? Request a quote and we’ll price your
        quantity.
      </p>
      <p
        className={result?.ok === false ? styles.error : styles.message}
        role="status"
        aria-live="polite"
      >
        {result?.message}{" "}
        {result?.ok ? (
          <Link href="/cart" className="link">
            View cart
          </Link>
        ) : result?.signIn ? (
          <Link
            href={`/business/sign-in?next=${encodeURIComponent(`/p/${slug}`)}`}
            className="link"
          >
            Sign in
          </Link>
        ) : null}
      </p>
    </div>
  );
}
