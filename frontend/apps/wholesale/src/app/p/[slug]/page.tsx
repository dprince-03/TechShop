import type { Metadata } from "next";
import Link from "next/link";
import { notFound } from "next/navigation";
import { connection } from "next/server";

import { artFor, attributeValue, formatKobo } from "@techshop/api-client";
import { Breadcrumbs, CategoryArt, Rating } from "@techshop/ui/components";
import { sites } from "@techshop/ui/sites";

import { QuoteBox } from "@/components/QuoteBox";
import { TierTable } from "@/components/TierTable";
import {
  getCategories,
  getProduct,
  tradePrices,
} from "@/features/catalogue/server";

import styles from "./product.module.css";

export async function generateMetadata(
  props: PageProps<"/p/[slug]">,
): Promise<Metadata> {
  const found = await getProduct((await props.params).slug);
  return found
    ? { title: `${found.product.name} | TechShop Wholesale & Retail` }
    : {};
}

/** The category's top-level parent (for breadcrumbs and placeholder art). */
async function parentOf(slug: string) {
  return (await getCategories()).find(
    (c) => c.slug === slug || c.subcategories.some((s) => s.apiSlug === slug),
  );
}

export default async function ProductPage(props: PageProps<"/p/[slug]">) {
  await connection();
  const { slug } = await props.params;
  const found = await getProduct(slug);
  if (!found) notFound();
  const { product, offer } = found;
  const [parent, trade] = await Promise.all([
    parentOf(product.category.Slug),
    tradePrices([offer.listingId]),
  ]);
  const tiers = trade?.tiers.get(offer.listingId);
  const specs = (product.attributes ?? [])
    .map((a) => ({ label: a.label, value: attributeValue(a) }))
    .filter((s): s is { label: string; value: string } => Boolean(s.value));

  return (
    <main id="main" className="section section--page">
      <div className="container container--wide stack stack--lg">
        <Breadcrumbs
          items={[
            { label: "Home", href: "/" },
            ...(parent
              ? [{ label: parent.name, href: `/c/${parent.slug}` }]
              : []),
            { label: product.name },
          ]}
        />
        <div className={styles.layout}>
          <div className="frame">
            <CategoryArt category={artFor(parent?.slug)} size="lg" />
          </div>
          <div className="stack stack--lg">
            <div className="stack stack--sm">
              {product.brand ? (
                <p className="eyebrow">{product.brand}</p>
              ) : null}
              <h1 className={styles.title}>{product.name}</h1>
              {offer.variantName ? (
                <p className="text-muted">{offer.variantName}</p>
              ) : null}
              {product.ratingCount ? (
                <Rating
                  average={product.ratingAvg ?? 0}
                  count={product.ratingCount}
                />
              ) : null}
              <p className="tabular-nums">
                Retail <strong>{formatKobo(offer.price)}</strong> each · Sold by
                TechShop
                {offer.warrantyMonths
                  ? ` · ${offer.warrantyMonths}-month warranty`
                  : ""}
              </p>
            </div>
            {tiers?.length ? (
              <section
                aria-labelledby="tiers-title"
                className="stack stack--sm"
              >
                <h2 id="tiers-title" className={styles.h2}>
                  Your trade prices
                </h2>
                <TierTable
                  tiers={tiers}
                  caption={`Trade prices for ${product.name}`}
                />
              </section>
            ) : (
              <TradeNote
                signedIn={trade !== null}
                tradeBuyer={trade?.tradeBuyer}
              />
            )}
            <QuoteBox
              slug={product.slug}
              name={product.name}
              listingId={offer.listingId}
              retail={{ amount: offer.price, currency: "NGN" }}
              tiers={tiers}
              inStock={product.inStock}
            />
            <p className="text-xs text-muted">
              Prices exclude delivery, which is worked out at checkout. VAT is
              shown on your invoice.
            </p>
          </div>
        </div>
        {product.description ? (
          <section aria-labelledby="about-title" className={styles.specs}>
            <h2 id="about-title" className={styles.h2}>
              About this product
            </h2>
            <p className="measure">{product.description}</p>
          </section>
        ) : null}
        {specs.length ? (
          <section aria-labelledby="specs-title" className={styles.specs}>
            <h2 id="specs-title" className={styles.h2}>
              Specifications
            </h2>
            <dl className={styles.specList}>
              {specs.map((s) => (
                <div key={s.label} className={styles.specRow}>
                  <dt>{s.label}</dt>
                  <dd>{s.value}</dd>
                </div>
              ))}
            </dl>
          </section>
        ) : null}
        <p className="text-sm text-muted">
          Looking for other sellers’ offers?{" "}
          <a href={`${sites.market}/p/${product.slug}`} className="link">
            See this product on the TechShop marketplace
          </a>
        </p>
      </div>
    </main>
  );
}

/** Why there's no tier table, and the next step to get one. */
function TradeNote({
  signedIn,
  tradeBuyer,
}: {
  signedIn: boolean;
  tradeBuyer?: boolean;
}) {
  if (tradeBuyer)
    return (
      <p className="text-sm text-muted">
        No quantity breaks on this item. Request a quote for a bulk price.
      </p>
    );
  return (
    <p className="text-sm text-muted">
      Members of a verified business see quantity price breaks here.{" "}
      {signedIn ? (
        <Link href="/account" className="link">
          Check your business account
        </Link>
      ) : (
        <Link href="/business/sign-in" className="link">
          Sign in to your business account
        </Link>
      )}
    </p>
  );
}
