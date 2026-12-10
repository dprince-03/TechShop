import type { Metadata } from "next";
import Link from "next/link";
import { connection } from "next/server";

import { PageHeader } from "@techshop/ui/components";

import { ProductGrid } from "@/features/catalogue/components/ProductGrid";
import { getCategories, listProducts } from "@/features/catalogue/server";

import styles from "../inner.module.css";

export const metadata: Metadata = {
  title: "Retail | TechShop Wholesale & Retail",
};

export default async function RetailPage(props: PageProps<"/retail">) {
  await connection();
  const sp = await props.searchParams;
  const cursor = typeof sp.cursor === "string" ? sp.cursor : undefined;
  const [categories, listing] = await Promise.all([
    getCategories(),
    listProducts({ sort: "best_selling", cursor }),
  ]);
  return (
    <main id="main" className="section section--page">
      <div className="container container--wide">
        <PageHeader
          eyebrow="Retail"
          title="Shop TechShop stock"
          lead="Buy one or a few items at our standard price — sold, shipped and warrantied by TechShop."
          breadcrumbs={[{ label: "Home", href: "/" }, { label: "Retail" }]}
        />
        <ul role="list" className={`cluster ${styles.chips}`}>
          {categories.map((c) => (
            <li key={c.slug}>
              <Link
                href={`/c/${c.slug}`}
                className="btn btn--sm btn--secondary"
              >
                {c.name}
              </Link>
            </li>
          ))}
        </ul>
        <ProductGrid
          listing={listing}
          nextHref={(c) => `/retail?cursor=${encodeURIComponent(c)}`}
          emptyTitle="Nothing in stock right now"
        />
      </div>
    </main>
  );
}
