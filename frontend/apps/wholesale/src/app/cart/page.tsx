import type { Metadata } from "next";
import Link from "next/link";
import { connection } from "next/server";

import { formatKobo } from "@techshop/api-client";
import { EmptyState, PageHeader } from "@techshop/ui/components";

import { CartLines } from "@/features/cart/components/CartLines";
import { getCart } from "@/features/cart/server";
import { bff } from "@/lib/bff";

import styles from "../inner.module.css";

export const metadata: Metadata = {
  title: "Cart | TechShop Wholesale & Retail",
  robots: { index: false },
};

export default async function CartPage() {
  await connection();
  const signedIn = Boolean(await bff.getSession());
  const cart = signedIn ? await getCart() : null;
  const lines = cart?.lines ?? [];

  return (
    <main id="main" className="section section--page">
      <div className="container stack stack--lg">
        <PageHeader
          title="Your cart"
          breadcrumbs={[{ label: "Home", href: "/" }, { label: "Cart" }]}
        />
        {!signedIn ? (
          <EmptyState
            icon="cart"
            title="Sign in to use your cart"
            action={
              <Link
                href="/business/sign-in?next=/cart"
                className="btn btn--primary"
              >
                Sign in
              </Link>
            }
          >
            Your wholesale cart is kept with your account, separate from your
            marketplace cart.
          </EmptyState>
        ) : !lines.length ? (
          <EmptyState
            icon="cart"
            title="Your cart is empty"
            action={
              <Link href="/retail" className="btn btn--secondary">
                Browse products
              </Link>
            }
          >
            Add TechShop stock at retail or trade prices, or request a quote for
            large orders.
          </EmptyState>
        ) : (
          <div className={styles.twoCol}>
            <CartLines
              lines={lines.map((l) => ({
                id: l.cartItemId,
                slug: l.productSlug,
                name: l.productName,
                variant: l.variantName ?? undefined,
                quantity: l.quantity,
                unitKobo: l.unitPriceKobo,
                totalKobo: l.lineTotalKobo,
                priceSource: l.priceSource,
                problem: l.problem ?? undefined,
              }))}
            />
            <aside className="card card--roomy stack" aria-labelledby="sum">
              <h2 id="sum" className="text-xl">
                Summary
              </h2>
              <dl className="stack stack--sm tabular-nums">
                <div className="cluster cluster--between">
                  <dt>Items</dt>
                  <dd>{formatKobo(cart!.itemsKobo)}</dd>
                </div>
                {cart!.discountKobo ? (
                  <div className="cluster cluster--between">
                    <dt>Discount</dt>
                    <dd>−{formatKobo(cart!.discountKobo)}</dd>
                  </div>
                ) : null}
                <div className="cluster cluster--between">
                  <dt>Delivery (estimate)</dt>
                  <dd>{formatKobo(cart!.deliveryKobo)}</dd>
                </div>
                <div className="cluster cluster--between">
                  <dt>
                    <strong>Total</strong>
                  </dt>
                  <dd>
                    <strong>{formatKobo(cart!.totalKobo)}</strong>
                  </dd>
                </div>
              </dl>
              <p className="text-xs text-muted">
                Delivery is confirmed for your address at checkout.
              </p>
              {cart!.purchasable ? (
                <Link href="/checkout" className="btn btn--primary btn--block">
                  Check out
                </Link>
              ) : (
                <p className="text-sm">
                  Fix the items marked above to check out.
                </p>
              )}
            </aside>
          </div>
        )}
      </div>
    </main>
  );
}
