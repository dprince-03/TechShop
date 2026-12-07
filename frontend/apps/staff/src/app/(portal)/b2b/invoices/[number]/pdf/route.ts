import type { NextRequest } from "next/server";

import { bff } from "@/lib/bff";

const INVOICE = /^INV-\d{1,12}$/;

/** The invoice PDF as the API renders it (the API checks the permission). */
export async function GET(
  _req: NextRequest,
  ctx: RouteContext<"/b2b/invoices/[number]/pdf">,
) {
  const { number } = await ctx.params;
  if (!INVOICE.test(number)) return new Response("Not found", { status: 404 });
  return bff.pdf(`/api/v1/staff/b2b/invoices/${number}/pdf`, `${number}.pdf`);
}
