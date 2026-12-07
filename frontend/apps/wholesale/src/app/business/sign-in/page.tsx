import type { Metadata } from "next";
import Link from "next/link";
import { redirect } from "next/navigation";

import { safeReturnPath } from "@techshop/bff";
import { PageHeader, SignInForm } from "@techshop/ui/components";

import { signInStep } from "@/features/auth/actions";
import { bff } from "@/lib/bff";

export const metadata: Metadata = {
  title: "Business sign in | TechShop Wholesale & Retail",
  robots: { index: false },
};

export default async function BusinessSignInPage(
  props: PageProps<"/business/sign-in">,
) {
  const sp = await props.searchParams;
  const next = safeReturnPath(
    typeof sp.next === "string" ? sp.next : "/account",
  );
  if (await bff.getSession()) redirect(next === "/" ? "/account" : next);
  return (
    <main id="main" className="section section--page">
      <div className="container container--narrow stack stack--lg">
        <PageHeader
          title="Business sign in"
          lead="Use your own mobile number. Your business accounts appear once you’re in."
          breadcrumbs={[
            { label: "Home", href: "/" },
            { label: "Business sign in" },
          ]}
        />
        <div className="card card--roomy">
          <SignInForm
            next={next === "/" ? "/account" : next}
            action={signInStep}
            welcome="Welcome to TechShop for business. What’s your name?"
          />
        </div>
        <p className="text-sm text-muted">
          New here?{" "}
          <Link href="/business/register" className="link">
            Open a business account
          </Link>
        </p>
      </div>
    </main>
  );
}
