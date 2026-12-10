import Link from "next/link";

import type { Product } from "@techshop/api-client";
import { EmptyState, ProductCard } from "@techshop/ui/components";

import type { Listing } from "../server";

/** A page of TechShop products with a "next page" link; never a dead end when empty. */
export function ProductGrid({
  listing,
  nextHref,
  emptyTitle,
}: {
  listing: Listing;
  /** Builds the next page's URL from the cursor. */
  nextHref: (cursor: string) => string;
  emptyTitle: string;
}) {
  if (!listing.items.length)
    return (
      <EmptyState
        icon="box"
        title={emptyTitle}
        action={
          <Link href="/quote" className="btn btn--secondary">
            Request a quote
          </Link>
        }
      >
        Tell us what you need and we’ll source it for you.
      </EmptyState>
    );
  return (
    <div className="stack stack--lg">
      <ul role="list" className="grid grid--catalog">
        {listing.items.map((p: Product) => (
          <li key={p.id}>
            <ProductCard product={p} href={`/p/${p.slug}`} />
          </li>
        ))}
      </ul>
      {listing.nextCursor ? (
        <Link
          href={nextHref(listing.nextCursor)}
          className="btn btn--secondary"
        >
          More products
        </Link>
      ) : null}
    </div>
  );
}
