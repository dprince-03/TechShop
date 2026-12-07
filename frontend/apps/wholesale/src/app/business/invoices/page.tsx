import { redirect } from "next/navigation";

/** Invoices live under each business account now; this older address forwards there. */
export default function InvoicesRedirect() {
  redirect("/account");
}
