import { bff } from "@/lib/bff";

const UUID = /^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$/i;

/** Streams the invoice PDF from the API with the person's session; the browser never holds the token. */
export async function GET(
  _req: Request,
  ctx: RouteContext<"/account/[id]/invoices/[number]/pdf">,
) {
  const { id, number } = await ctx.params;
  if (!UUID.test(id) || !/^INV-\d{1,12}$/.test(number))
    return new Response("Not found", { status: 404 });
  return bff.pdf(
    `/api/v1/business/${id}/invoices/${number}/pdf`,
    `${number}.pdf`,
  );
}
