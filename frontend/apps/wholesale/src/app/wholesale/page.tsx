import type { Metadata } from "next";
import Link from "next/link";
import { connection } from "next/server";

import { PageHeader } from "@techshop/ui/components";

import { currentBuyer } from "@/features/catalogue/buyer";
import { ProductGrid } from "@/features/catalogue/components/ProductGrid";
import { listProducts } from "@/features/catalogue/server";

export const metadata: Metadata = {
  title: "Trade prices | TechShop Wholesale & Retail",
};

export default async function TradePricesPage(props: PageProps<"/wholesale">) {
  await connection();
  const sp = await props.searchParams;
  const cursor = typeof sp.cursor === "string" ? sp.cursor : undefined;
  const [buyer, listing] = await Promise.all([
    currentBuyer(),
    listProducts({ sort: "best_selling", cursor }),
  ]);
  return (
    <main id="main" className="section section--page">
      <div className="container container--wide stack stack--lg">
        <PageHeader
          eyebrow="Wholesale"
          title="Trade prices"
          lead="Unit prices drop at each quantity break. They’re shown to members of a verified business on every product page, and apply when you order for the business."
          breadcrumbs={[
            { label: "Home", href: "/" },
            { label: "Trade prices" },
          ]}
          actions={
            <Link href="/quote" className="btn btn--inverse">
              Request a custom quote
            </Link>
          }
        />
        <div className="card card--roomy stack stack--sm" role="note">
          {buyer.kind === "business" ? (
            <p>
              You’re buying for{" "}
              <strong>{buyer.businesses.map((b) => b.name).join(", ")}</strong>.
              Open any product to see your quantity breaks.
            </p>
          ) : buyer.kind === "person" ? (
            <p>
              Trade prices need a verified business.{" "}
              <Link href="/account" className="link">
                Check your business account
              </Link>{" "}
              or{" "}
              <Link href="/business/register" className="link">
                register one
              </Link>
              .
            </p>
          ) : (
            <p>
              <Link href="/business/sign-in?next=/wholesale" className="link">
                Sign in
              </Link>{" "}
              to see your trade prices, or{" "}
              <Link href="/business/register" className="link">
                open a business account
              </Link>
              .
            </p>
          )}
        </div>
        <ProductGrid
          listing={listing}
          nextHref={(c) => `/wholesale?cursor=${encodeURIComponent(c)}`}
          emptyTitle="Nothing in stock right now"
        />
      </div>
    </main>
  );
}
