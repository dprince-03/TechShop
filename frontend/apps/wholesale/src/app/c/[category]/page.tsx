import type { Metadata } from "next";
import { notFound } from "next/navigation";
import { connection } from "next/server";

import { PageHeader } from "@techshop/ui/components";

import { ProductGrid } from "@/features/catalogue/components/ProductGrid";
import { getCategory, listProducts } from "@/features/catalogue/server";

export async function generateMetadata(
  props: PageProps<"/c/[category]">,
): Promise<Metadata> {
  const c = await getCategory((await props.params).category);
  return c ? { title: `${c.name} | TechShop Wholesale & Retail` } : {};
}

export default async function CategoryPage(props: PageProps<"/c/[category]">) {
  await connection();
  const [{ category: slug }, sp] = await Promise.all([
    props.params,
    props.searchParams,
  ]);
  const category = await getCategory(slug);
  if (!category) notFound();
  const cursor = typeof sp.cursor === "string" ? sp.cursor : undefined;
  const listing = await listProducts({ category: slug, cursor });

  return (
    <main id="main" className="section section--page">
      <div className="container container--wide stack stack--lg">
        <PageHeader
          title={category.name}
          lead={
            category.description ||
            "TechShop’s own stock: buy at retail, or sign in with a verified business account for quantity prices."
          }
          breadcrumbs={[
            { label: "Home", href: "/" },
            { label: "Categories", href: "/categories" },
            { label: category.name },
          ]}
        />
        <ProductGrid
          listing={listing}
          nextHref={(c) => `/c/${slug}?cursor=${encodeURIComponent(c)}`}
          emptyTitle={`No ${category.name.toLowerCase()} in stock right now`}
        />
      </div>
    </main>
  );
}
