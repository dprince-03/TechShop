import type { Metadata } from "next";
import Link from "next/link";

import { PageHeader } from "@techshop/ui/components";

import { PrivacyForm } from "@/features/privacy/PrivacyForm";
import { readChoices } from "@/features/privacy/server";

export const metadata: Metadata = {
  title: "Privacy choices | TechShop Market",
};

export default async function PrivacyChoices() {
  const choices = await readChoices();
  return (
    <main id="main" className="section section--page">
      <div className="container container--narrow stack stack--lg">
        <PageHeader
          title="Privacy choices"
          lead="Choose what we may record while you shop. You can change this at any time."
          breadcrumbs={[
            { label: "Home", href: "/" },
            { label: "Privacy choices" },
          ]}
        />
        <PrivacyForm initial={choices} />
        <p className="text-muted">
          More detail is in our{" "}
          <Link href="/legal/privacy" className="link">
            privacy notice
          </Link>{" "}
          and{" "}
          <Link href="/legal/cookies" className="link">
            cookie notice
          </Link>
          . To get a copy of your data or delete your account, go to{" "}
          <Link href="/account" className="link">
            your account
          </Link>
          .
        </p>
      </div>
    </main>
  );
}
