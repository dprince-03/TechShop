import type { Metadata } from "next";
import Link from "next/link";
import { connection } from "next/server";

import { EmptyState, PageHeader } from "@techshop/ui/components";

import { InviteAccept } from "@/features/business/components/InviteAccept";
import { bff } from "@/lib/bff";

export const metadata: Metadata = {
  title: "Join a business | TechShop Wholesale & Retail",
  robots: { index: false },
};

export default async function InvitePage(props: PageProps<"/invite">) {
  await connection();
  const sp = await props.searchParams;
  const token = typeof sp.token === "string" ? sp.token.slice(0, 200) : "";
  const session = await bff.getSession();
  let preview: { business: string; role: string; sentTo: string } | null = null;
  if (token) {
    preview = await (
      await bff.clientApi()
    )
      .post("/api/v1/business-invites/preview", { body: { token } })
      .catch(() => null);
  }
  return (
    <main id="main" className="section section--page">
      <div className="container container--narrow stack stack--lg">
        <PageHeader
          title="Join a business"
          breadcrumbs={[
            { label: "Home", href: "/" },
            { label: "Join a business" },
          ]}
        />
        {!preview ? (
          <EmptyState
            icon="user"
            title="This invitation isn’t valid"
            action={
              <Link className="btn btn--secondary" href="/">
                Go to the home page
              </Link>
            }
          >
            It may have expired or been cancelled. Ask the person who invited
            you to send a new one.
          </EmptyState>
        ) : (
          <div className="card card--roomy stack">
            <p>
              You’re invited to join <strong>{preview.business}</strong> as{" "}
              {preview.role === "admin" ? "an admin" : `a ${preview.role}`}. It
              was sent to {preview.sentTo}.
            </p>
            {session ? (
              <InviteAccept token={token} />
            ) : (
              <Link
                className="btn btn--primary"
                href={`/business/sign-in?next=${encodeURIComponent(`/invite?token=${token}`)}`}
              >
                Sign in with {preview.sentTo} to accept
              </Link>
            )}
          </div>
        )}
      </div>
    </main>
  );
}
