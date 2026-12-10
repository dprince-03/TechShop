"use server";

import { normaliseNigerianPhone } from "@techshop/api-client";
import { failure, type ActionState } from "@techshop/bff";

import { bff } from "@/lib/bff";

import { incomeOptions, slotOptions } from "./labels";

export type CarFormState = ActionState & { reference?: string; done?: string };

const text = (form: FormData, name: string, max = 200) =>
  String(form.get(name) ?? "")
    .trim()
    .slice(0, max);

const SLUG = /^[a-z0-9-]{3,120}$/;

/** Signed-in shoppers send their session (the request is linked to them); guests send their IP. */
async function api() {
  return (await bff.getSession()) ? bff.api() : bff.clientApi();
}

const invalid = (errors: Record<string, string>): CarFormState => ({
  ok: false,
  message: "Check the highlighted fields.",
  errors,
});

/** Asks the dealer for a viewing. The API checks the date window, duplicates and limits. */
export async function requestViewing(
  slug: string,
  _prev: CarFormState,
  form: FormData,
): Promise<CarFormState> {
  if (!SLUG.test(slug))
    return { ok: false, message: "This car can’t be found." };
  const name = text(form, "name", 120);
  const phone = normaliseNigerianPhone(text(form, "phone", 20));
  const date = text(form, "date", 10);
  const slot = slotOptions.find(
    (s) => s.value === text(form, "slot", 20),
  )?.value;
  const errors: Record<string, string> = {};
  if (name.length < 2)
    errors.name = "Enter your name so the dealer knows who to expect.";
  if (!phone)
    errors.phone = "Enter a Nigerian mobile number, for example 0803 123 4567.";
  if (!/^\d{4}-\d{2}-\d{2}$/.test(date))
    errors.date = "Choose a day for the viewing.";
  if (!slot) errors.slot = "Choose a time.";
  if (Object.keys(errors).length) return invalid(errors);
  try {
    const r = await (
      await api()
    ).post("/api/v1/cars/{slug}/viewings", {
      path: { slug },
      body: {
        name,
        phone: phone!,
        date,
        slot: slot!,
        notes: text(form, "notes", 500) || undefined,
        website: text(form, "website", 100) || undefined,
      },
    });
    return {
      ok: true,
      reference: r.reference,
      done: `We’ve sent your request to the dealer. They’ll call ${phone} to confirm the time, and we’ve texted you the details.`,
    };
  } catch (e) {
    return failure(e, "We couldn’t send your request. Please try again.");
  }
}

/** Sends a financing enquiry. Details go to a finance partner only with the customer's consent. */
export async function askFinancing(
  slug: string,
  _prev: CarFormState,
  form: FormData,
): Promise<CarFormState> {
  if (!SLUG.test(slug))
    return { ok: false, message: "This car can’t be found." };
  const name = text(form, "name", 120);
  const phone = normaliseNigerianPhone(text(form, "phone", 20));
  const email = text(form, "email", 200);
  const income = incomeOptions.find(
    (o) => o.value === text(form, "incomeBand", 20),
  )?.value;
  const downRaw = text(form, "downPayment", 12).replace(/[,\s₦]/g, "");
  const errors: Record<string, string> = {};
  if (name.length < 2) errors.name = "Enter your name.";
  if (!phone) errors.phone = "Enter a Nigerian mobile number.";
  if (email && !/^[^\s@]+@[^\s@]+\.[^\s@]+$/.test(email))
    errors.email = "Enter a valid email, or leave it empty.";
  if (downRaw && !/^\d{1,10}$/.test(downRaw))
    errors.downPayment = "Enter an amount in naira, digits only.";
  if (Object.keys(errors).length) return invalid(errors);
  try {
    await (
      await api()
    ).post("/api/v1/cars/{slug}/financing", {
      path: { slug },
      body: {
        name,
        phone: phone!,
        email: email || undefined,
        incomeBand: income,
        downPaymentKobo: downRaw ? Number(downRaw) * 100 : undefined,
        shareConsent: form.get("shareConsent") === "on",
        website: text(form, "website", 100) || undefined,
      },
    });
    return {
      ok: true,
      done: "Thanks. Our car team will call you to talk through financing.",
    };
  } catch (e) {
    return failure(e, "We couldn’t send your enquiry. Please try again.");
  }
}
