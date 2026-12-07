import { redirect } from "next/navigation";

import { safeReturnPath } from "@techshop/bff";

/** The shared session code sends people to /sign-in; on this site that's the business sign-in. */
export default async function SignInRedirect(props: PageProps<"/sign-in">) {
  const sp = await props.searchParams;
  const next = safeReturnPath(
    typeof sp.next === "string" ? sp.next : "/account",
  );
  redirect(`/business/sign-in?next=${encodeURIComponent(next)}`);
}
