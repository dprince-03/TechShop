"use server";

import { redirect } from "next/navigation";

import { createAuthFlow, type AuthStep } from "@techshop/bff";

import { bff } from "@/lib/bff";

const flow = createAuthFlow(bff);

/** One action for every sign-in step (the form's `intent` says which); works as a plain post. */
export async function signInStep(
  _prev: AuthStep,
  form: FormData,
): Promise<AuthStep> {
  const result = await flow.handle(form);
  if (result.step === "done") redirect(result.next);
  return result;
}

/** Confirms an authenticator code before a sensitive change (invites, credit, transfer account). */
export async function confirmStepUp(
  code: string,
): Promise<{ ok: boolean; message: string }> {
  return (await bff.stepUp(code))
    ? { ok: true, message: "Confirmed." }
    : {
        ok: false,
        message: "That code isn’t right. Codes change every 30 seconds.",
      };
}

export async function signOut() {
  await bff.signOut();
  redirect("/");
}
