import type { Metadata } from "next";
import { redirect } from "next/navigation";
import { connection } from "next/server";

import { formatKobo } from "@techshop/api-client";
import { PageHeader } from "@techshop/ui/components";
import { sites } from "@techshop/ui/sites";

import { newKey } from "@/features/business/actions";
import { addresses, credit, states } from "@/features/business/server";
import { getCart } from "@/features/cart/server";
import { currentBuyer } from "@/features/catalogue/buyer";
import { CheckoutForm } from "@/features/checkout/components/CheckoutForm";
import { bff } from "@/lib/bff";

export const metadata: Metadata = {
  title: "Checkout | TechShop Wholesale & Retail",
  robots: { index: false },
};

/** Credit left to spend for a business, or 0 (not approved, or the person can't see it). */
async function creditLeft(businessId: string): Promise<number> {
  try {
    const c = await credit(businessId);
    return c?.status === "approved" ? c.availableKobo : 0;
  } catch {
    return 0;
  }
}

export default async function CheckoutPage() {
  await connection();
  await bff.requireSession("/checkout");
  const cart = await getCart();
  if (!cart?.lines?.length || !cart.purchasable) redirect("/cart");
  const buyer = await currentBuyer();
  const list = buyer.kind === "business" ? buyer.businesses : [];
  const [addr, st, key, credits] = await Promise.all([
    addresses(),
    states(),
    newKey(),
    Promise.all(list.map((b) => creditLeft(b.id))),
  ]);

  return (
    <main id="main" className="section section--page">
      <div className="container container--narrow stack stack--lg">
        <PageHeader
          title="Checkout"
          lead={`${cart.lines.length} item${cart.lines.length === 1 ? "" : "s"}, ${formatKobo(cart.totalKobo)} with estimated delivery.`}
          breadcrumbs={[
            { label: "Home", href: "/" },
            { label: "Cart", href: "/cart" },
            { label: "Checkout" },
          ]}
        />
        <div className="card card--roomy">
          <CheckoutForm
            businesses={list.map((b, i) => ({ ...b, creditKobo: credits[i] }))}
            addresses={addr.map((a) => ({
              id: a.id,
              recipientName: a.recipientName,
              line1: a.line1,
              city: a.city,
              stateCode: a.stateCode,
            }))}
            states={st}
            idempotencyKey={key}
            totalKobo={cart.totalKobo}
            personalOrdersUrl={`${sites.market}/account`}
          />
        </div>
      </div>
    </main>
  );
}
