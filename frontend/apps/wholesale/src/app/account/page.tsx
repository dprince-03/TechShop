import type { Metadata } from "next";
import Link from "next/link";
import { connection } from "next/server";

import {
  EmptyState,
  PageHeader,
  Status,
  humanise,
} from "@techshop/ui/components";

import { signOut } from "@/features/auth/actions";
import { tone } from "@/features/business/components/AccountShell";
import { myBusinesses } from "@/features/business/server";
import { bff } from "@/lib/bff";

export const metadata: Metadata = {
  title: "Your business accounts | TechShop Wholesale & Retail",
  robots: { index: false },
};

export default async function AccountsPage() {
  await connection();
  await bff.requireSession("/account");
  const list = await myBusinesses();
  return (
    <main id="main" className="section section--page">
      <div className="container stack stack--lg">
        <PageHeader
          title="Your business accounts"
          breadcrumbs={[{ label: "Home", href: "/" }, { label: "Account" }]}
          actions={
            <form action={signOut}>
              <button className="btn btn--ghost btn--sm">Sign out</button>
            </form>
          }
        />
        {list.length ? (
          <ul
            className="grid"
            style={{ ["--grid-min" as string]: "18rem" }}
            role="list"
          >
            {list.map((b) => (
              <li key={b.id}>
                <Link
                  href={`/account/${b.id}`}
                  className="card card--interactive stack stack--sm"
                  style={{ display: "block" }}
                >
                  <strong>{b.legalName}</strong>
                  <Status label={humanise(b.status)} tone={tone(b.status)} />
                  <span className="text-sm text-muted">
                    You’re {b.role === "admin" ? "an admin" : `a ${b.role}`}
                  </span>
                </Link>
              </li>
            ))}
          </ul>
        ) : (
          <EmptyState
            icon="user"
            title="You’re not part of a business yet"
            action={
              <Link href="/business/register" className="btn btn--primary">
                Register a business
              </Link>
            }
          >
            Register yours, or ask a colleague who is an admin to invite you.
          </EmptyState>
        )}
      </div>
    </main>
  );
}
