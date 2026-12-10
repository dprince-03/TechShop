import type { Metadata } from "next";
import Link from "next/link";
import { connection } from "next/server";

import { artFor } from "@techshop/api-client";
import { CategoryArt, EmptyState, PageHeader } from "@techshop/ui/components";

import { getCategories } from "@/features/catalogue/server";

import styles from "../inner.module.css";

export const metadata: Metadata = {
  title: "Categories | TechShop Wholesale & Retail",
};

export default async function CategoriesPage() {
  await connection(); // the tree comes from the API (cached five minutes), not the build
  const categories = await getCategories();
  return (
    <main id="main" className="section section--page">
      <div className="container">
        <PageHeader
          title="Categories"
          breadcrumbs={[{ label: "Home", href: "/" }, { label: "Categories" }]}
        />
        {categories.length ? (
          <ul role="list" className={`grid ${styles.categories}`}>
            {categories.map((c) => (
              <li key={c.slug}>
                <Link href={`/c/${c.slug}`} className={styles.categoryTile}>
                  <CategoryArt category={artFor(c.slug)} size="sm" />
                  <span className="stack stack--sm">
                    <strong>{c.name}</strong>
                    <span className="text-xs text-muted">
                      {c.description ||
                        c.subcategories.map((s) => s.name).join(" · ")}
                    </span>
                  </span>
                </Link>
              </li>
            ))}
          </ul>
        ) : (
          <EmptyState icon="box" title="Categories aren’t available right now">
            Please try again in a moment.
          </EmptyState>
        )}
      </div>
    </main>
  );
}
