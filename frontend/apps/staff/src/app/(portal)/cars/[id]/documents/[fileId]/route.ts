import { NextResponse, type NextRequest } from "next/server";

import { bff } from "@/lib/bff";

const UUID = /^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$/i;

/**
 * Opens a car paper. The short-lived link is requested only on click, so the API's audit log
 * records real views. The API checks `cars.view`.
 */
export async function GET(
  req: NextRequest,
  ctx: RouteContext<"/cars/[id]/documents/[fileId]">,
) {
  const { fileId } = await ctx.params;
  if (!UUID.test(fileId)) return new NextResponse("Not found", { status: 404 });
  if (!(await bff.getSession()))
    return NextResponse.redirect(new URL("/sign-in", req.url));
  try {
    const { url } = await (
      await bff.api()
    ).get("/api/v1/files/{id}/url", {
      path: { id: fileId },
      init: { cache: "no-store" },
    });
    return NextResponse.redirect(url, {
      headers: {
        "Cache-Control": "no-store",
        "Referrer-Policy": "no-referrer",
      },
    });
  } catch {
    return new NextResponse("This paper isn’t available.", { status: 404 });
  }
}
