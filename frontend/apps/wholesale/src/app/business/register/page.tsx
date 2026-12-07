import type { Metadata } from "next";
import Link from "next/link";
import { connection } from "next/server";

import { EmptyState, PageHeader } from "@techshop/ui/components";

import { RegisterForm } from "@/features/business/components/AccountForms";
import { states } from "@/features/business/server";
import { bff } from "@/lib/bff";

export const metadata: Metadata = {
  title: "Open a business account | TechShop Wholesale & Retail",
};

export default async function RegisterPage() {
  await connection();
  const session = await bff.getSession();
  return (
    <main id="main" className="section section--page">
      <div className="container container--narrow stack stack--lg">
        <PageHeader
          eyebrow="Business"
          title="Open a business account"
          lead="Trade prices, quotes, VAT invoices and, once approved, credit terms."
          breadcrumbs={[
            { label: "Home", href: "/" },
            { label: "Open a business account" },
          ]}
        />
        {session ? (
          <div className="card card--roomy">
            <RegisterForm states={await states()} />
          </div>
        ) : (
          <EmptyState
            icon="user"
            title="First, sign in as yourself"
            action={
              <Link
                href="/business/sign-in?next=/business/register"
                className="btn btn--primary"
              >
                Sign in or create your login
              </Link>
            }
          >
            Each colleague signs in with their own phone number. You then
            register the business and invite your team.
          </EmptyState>
        )}
      </div>
    </main>
  );
}
