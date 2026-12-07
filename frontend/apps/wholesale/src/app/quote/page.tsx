import type { Metadata } from "next";
import { connection } from "next/server";

import { PageHeader } from "@techshop/ui/components";

import { QuoteRequestForm } from "@/features/business/components/QuoteRequestForm";
import { myBusinesses, states } from "@/features/business/server";
import { bff } from "@/lib/bff";

export const metadata: Metadata = {
  title: "Request a quote | TechShop Wholesale & Retail",
  description:
    "Tell us what your organisation needs and we’ll send a priced quote.",
};

export default async function QuotePage() {
  await connection();
  const businesses = (await bff.getSession())
    ? (await myBusinesses().catch(() => [])).filter(
        (b) => b.status === "active",
      )
    : [];
  return (
    <main id="main" className="section section--page">
      <div className="container container--narrow stack stack--lg">
        <PageHeader
          eyebrow="Business"
          title="Request a quote"
          lead="Bulk orders, mixed devices or something we don’t list: tell us what you need and we’ll price it."
          breadcrumbs={[
            { label: "Home", href: "/" },
            { label: "Request a quote" },
          ]}
        />
        <div className="card card--roomy">
          <QuoteRequestForm
            states={await states()}
            businesses={businesses.map((b) => ({
              id: b.id,
              name: b.legalName,
            }))}
          />
        </div>
      </div>
    </main>
  );
}
