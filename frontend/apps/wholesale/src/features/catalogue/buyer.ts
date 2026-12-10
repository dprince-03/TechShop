import "server-only";

import { myBusinesses } from "@/features/business/server";
import { bff } from "@/lib/bff";

export type Buyer =
  | { kind: "guest" }
  | { kind: "person" } // signed in, no active business
  | { kind: "business"; businesses: { id: string; name: string }[] };

/** Who is shopping: decides which prices and checkout the site offers. */
export async function currentBuyer(): Promise<Buyer> {
  if (!(await bff.getSession())) return { kind: "guest" };
  try {
    const active = (await myBusinesses()).filter((b) => b.status === "active");
    return active.length
      ? {
          kind: "business",
          businesses: active.map((b) => ({ id: b.id, name: b.legalName })),
        }
      : { kind: "person" };
  } catch {
    return { kind: "person" };
  }
}
