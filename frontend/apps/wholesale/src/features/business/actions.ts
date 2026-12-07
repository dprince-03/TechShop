"use server";

import { randomUUID } from "node:crypto";

import { redirect } from "next/navigation";

import { normaliseNigerianPhone } from "@techshop/api-client";
import { failure, type ActionState } from "@techshop/bff";

import { act, nairaToKobo, text, UUID } from "@/lib/actions";
import { bff } from "@/lib/bff";

import { safePaymentUrl } from "./payment";

const QUOTE = /^QT-\d{1,12}$/;
const INVOICE = /^INV-\d{1,12}$/;
const STATE = /^[A-Z]{2}$/;
const TYPES = [
  "office_sme",
  "school",
  "reseller",
  "government",
  "ngo",
  "healthcare",
  "other",
] as const;
const SIZES = ["1-10", "11-50", "51-200", "201-1000", "1000+"] as const;
const ROLES = ["admin", "buyer", "approver"] as const;
type Provider = "paystack" | "moniepoint" | "opay";
const PROVIDERS: Provider[] = ["paystack", "moniepoint", "opay"];

/** What a payment step hands back when there's no hosted page to go to (bank transfer, approval). */
export type PayState = ActionState & {
  transfer?: {
    bankName?: string;
    accountNumber?: string;
    amountKobo?: number;
    expiresAt?: string;
  };
  orderNumber?: string;
};

/** Registers the business; the person becomes its first admin, and staff verify it. */
export async function registerBusiness(
  _prev: ActionState,
  form: FormData,
): Promise<ActionState> {
  const type = TYPES.find((t) => t === form.get("type"));
  const sizeBand = SIZES.find((s) => s === form.get("sizeBand"));
  const stateCode = text(form, "stateCode", 2).toUpperCase();
  const phone = normaliseNigerianPhone(text(form, "phone", 20));
  const errors: Record<string, string> = {};
  if (text(form, "legalName", 160).length < 2)
    errors.legalName = "Enter the name on your CAC certificate";
  if (!type) errors.type = "Choose the kind of organisation";
  if (!STATE.test(stateCode)) errors.stateCode = "Choose a state";
  if (text(form, "addressLine", 200).length < 5)
    errors.addressLine = "Enter the street address";
  if (text(form, "city", 80).length < 2) errors.city = "Enter the city or town";
  if (!phone) errors.phone = "Enter a Nigerian phone number";
  if (!/^(RC|BN|IT)?\s*\d{1,10}$/i.test(text(form, "rcNumber", 20)))
    errors.rcNumber = "Enter the CAC number, for example RC1234567";
  if (!/^[^\s@]+@[^\s@]+\.[^\s@]+$/.test(text(form, "email", 254)))
    errors.email = "Enter the email for invoices";
  if (Object.keys(errors).length)
    return { ok: false, message: "Check the highlighted fields.", errors };
  let id = "";
  const result = await act(async (api) => {
    const b = await api.post("/api/v1/business", {
      body: {
        legalName: text(form, "legalName", 160),
        type: type!,
        rcNumber: text(form, "rcNumber", 20),
        tin: text(form, "tin", 14) || undefined,
        sizeBand: sizeBand ?? "",
        email: text(form, "email", 254),
        phone: phone!,
        addressLine: text(form, "addressLine", 200),
        city: text(form, "city", 80),
        stateCode,
      },
    });
    id = b.id;
  }, "Registered.");
  if (result.ok && id) redirect(`/account/${id}?registered=1`);
  return result;
}

/**
 * Asks for a quote. Members of a business send its ID; anyone else gives company and contact
 * details. Lines are free text ("20 x HP ProBook 450 G10, 16GB") plus a quantity.
 */
export async function requestQuote(
  _prev: ActionState & { quoteNumber?: string },
  form: FormData,
): Promise<ActionState & { quoteNumber?: string }> {
  const businessId = text(form, "businessId", 36);
  const lines: { description: string; quantity: number }[] = [];
  for (let i = 0; i < 20; i++) {
    const description = text(form, `item.${i}`, 300);
    if (!description) continue;
    const quantity = Number(text(form, `qty.${i}`, 6) || "1");
    if (!Number.isInteger(quantity) || quantity < 1)
      return {
        ok: false,
        message: "Quantities must be whole numbers.",
        errors: { [`qty.${i}`]: "Whole number" },
      };
    lines.push({ description, quantity });
  }
  if (!lines.length)
    return {
      ok: false,
      message: "Tell us what you need.",
      errors: { "item.0": "Describe at least one item" },
    };
  const member = UUID.test(businessId) && (await bff.getSession());
  const phone = text(form, "contactPhone", 20);
  const errors: Record<string, string> = {};
  if (!member) {
    if (text(form, "companyName", 160).length < 2)
      errors.companyName = "Enter your organisation’s name";
    if (text(form, "contactName", 120).length < 2)
      errors.contactName = "Enter your name";
    if (!normaliseNigerianPhone(phone))
      errors.contactPhone = "Enter a Nigerian phone number";
  }
  const deliveryState = text(form, "deliveryState", 2).toUpperCase();
  if (deliveryState && !STATE.test(deliveryState))
    errors.deliveryState = "Choose a state";
  if (Object.keys(errors).length)
    return { ok: false, message: "Check the highlighted fields.", errors };
  try {
    const api = member
      ? await bff.api({ refresh: true })
      : await bff.clientApi();
    const r = await api.post("/api/v1/quotes", {
      body: {
        businessId: member ? businessId : undefined,
        companyName: member ? undefined : text(form, "companyName", 160),
        contactName: member ? undefined : text(form, "contactName", 120),
        contactPhone: member
          ? undefined
          : (normaliseNigerianPhone(phone) ?? undefined),
        contactEmail: member
          ? undefined
          : text(form, "contactEmail", 254) || undefined,
        deliveryState: deliveryState || undefined,
        neededBy: /^\d{4}-\d{2}-\d{2}$/.test(text(form, "neededBy", 10))
          ? text(form, "neededBy", 10)
          : undefined,
        needsVatInvoice: form.get("needsVatInvoice") === "on",
        wantsCredit: form.get("wantsCredit") === "on",
        notes: text(form, "notes", 1000) || undefined,
        website: text(form, "website", 200),
        lines,
      },
    });
    return {
      ok: true,
      message: `Request ${r.quoteNumber} received. We reply within one working day.`,
      quoteNumber: r.quoteNumber,
    };
  } catch (e) {
    return failure(e);
  }
}

/** Accepts a sent quote. Card and one-time transfer go to payment; on account places it now. */
export async function acceptQuote(
  businessId: string,
  number: string,
  _prev: PayState,
  form: FormData,
): Promise<PayState> {
  if (!UUID.test(businessId) || !QUOTE.test(number))
    return { ok: false, message: "Unknown quote." };
  const provider = form.get("provider");
  const how =
    provider === "credit" ? "credit" : PROVIDERS.find((p) => p === provider);
  let addressId = text(form, "addressId", 36);
  if (!how) return { ok: false, message: "Choose how you’ll pay." };
  const key = text(form, "key", 36);
  if (!UUID.test(key))
    return { ok: false, message: "Reload the page and try again." };
  const api = await bff.api({ refresh: true });
  let url: string | undefined;
  let state: PayState;
  try {
    if (addressId === "new") {
      const errors: Record<string, string> = {};
      const phone = normaliseNigerianPhone(text(form, "phone", 20));
      const stateCode = text(form, "stateCode", 2).toUpperCase();
      if (text(form, "recipientName", 120).length < 2)
        errors.recipientName = "Who receives the goods";
      if (!phone) errors.phone = "Enter a Nigerian phone number";
      if (text(form, "line1", 200).length < 3)
        errors.line1 = "Enter the street address";
      if (text(form, "city", 80).length < 2) errors.city = "Enter the city";
      if (!STATE.test(stateCode)) errors.stateCode = "Choose a state";
      if (Object.keys(errors).length)
        return { ok: false, message: "Check the delivery address.", errors };
      const a = await api.post("/api/v1/me/addresses", {
        body: {
          recipientName: text(form, "recipientName", 120),
          phone: phone!,
          line1: text(form, "line1", 200),
          city: text(form, "city", 80),
          stateCode,
        },
      });
      addressId = a.id;
    }
    if (!UUID.test(addressId))
      return { ok: false, message: "Choose where to deliver." };
    const placed = await api.post(
      "/api/v1/business/{businessId}/quotes/{number}/accept",
      {
        path: { businessId, number },
        idempotencyKey: key,
        body: { addressId, provider: how },
      },
    );
    const p = placed.payment;
    const n = placed.orderNumber;
    if (p?.status === "awaiting_approval")
      state = {
        ok: true,
        orderNumber: n,
        message: `Order ${n} is above your limit and is waiting for an approver.`,
      };
    else if (how === "credit" || p?.status === "succeeded")
      state = {
        ok: true,
        orderNumber: n,
        message: `Order ${n} placed on account. Your invoice follows when it ships.`,
      };
    else {
      url = safePaymentUrl(p?.checkoutUrl, bff.config().apiUrl);
      state = {
        ok: true,
        orderNumber: n,
        transfer: p?.transfer,
        message: p?.message ?? `Order ${n} placed. Pay into the account below.`,
      };
    }
  } catch (e) {
    return failure(e);
  }
  if (url) redirect(url);
  return state;
}

export async function declineQuote(
  businessId: string,
  number: string,
  reason: string,
): Promise<ActionState> {
  if (!UUID.test(businessId) || !QUOTE.test(number))
    return { ok: false, message: "Unknown quote." };
  return act(
    (api) =>
      api.post("/api/v1/business/{businessId}/quotes/{number}/decline", {
        path: { businessId, number },
        body: { reason: reason.trim().slice(0, 300) || "No longer needed" },
      }),
    "Quote declined.",
  );
}

/** Pays (part of) an invoice by card or a one-time transfer. */
export async function payInvoice(
  businessId: string,
  number: string,
  _prev: PayState,
  form: FormData,
): Promise<PayState> {
  if (!UUID.test(businessId) || !INVOICE.test(number))
    return { ok: false, message: "Unknown invoice." };
  const provider = PROVIDERS.find((p) => p === form.get("provider"));
  const amountKobo = nairaToKobo(text(form, "amount", 20));
  const key = text(form, "key", 36);
  if (!provider) return { ok: false, message: "Choose how you’ll pay." };
  if (!amountKobo)
    return {
      ok: false,
      message: "Enter the amount in naira.",
      errors: { amount: "Enter an amount" },
    };
  if (!UUID.test(key))
    return { ok: false, message: "Reload the page and try again." };
  let url: string | undefined;
  try {
    const p = await (
      await bff.api({ refresh: true })
    ).post("/api/v1/business/{businessId}/invoices/{number}/payments", {
      path: { businessId, number },
      idempotencyKey: key,
      body: { provider, amountKobo },
    });
    url = safePaymentUrl(p.checkoutUrl, bff.config().apiUrl);
    if (!url)
      return {
        ok: true,
        transfer: p.transfer,
        message:
          p.message ?? "Pay into the account below; we match it automatically.",
      };
  } catch (e) {
    return failure(e);
  }
  redirect(url);
}

export async function applyForCredit(
  businessId: string,
  _prev: ActionState,
  form: FormData,
): Promise<ActionState> {
  if (!UUID.test(businessId))
    return { ok: false, message: "Unknown business." };
  const limitKobo = nairaToKobo(text(form, "limit", 20));
  const termDays = Number(form.get("termDays"));
  const note = text(form, "note", 500);
  if (!limitKobo)
    return {
      ok: false,
      message: "Enter the limit you need.",
      errors: { limit: "Enter an amount" },
    };
  if (![7, 14, 30, 60, 90].includes(termDays))
    return { ok: false, message: "Choose a payment term." };
  return act(
    (api) =>
      api.post("/api/v1/business/{businessId}/credit", {
        path: { businessId },
        body: {
          limitKobo,
          termDays: termDays as 7 | 14 | 30 | 60 | 90,
          note: note || undefined,
        },
      }),
    "Application sent. Our credit team will be in touch.",
  );
}

/** Opens the business's permanent transfer account. BVN or NIN goes to the bank only. */
export async function openTransferAccount(
  businessId: string,
  _prev: ActionState,
  form: FormData,
): Promise<ActionState> {
  if (!UUID.test(businessId))
    return { ok: false, message: "Unknown business." };
  const kind = form.get("idType") === "nin" ? "nin" : "bvn";
  const value = text(form, "idNumber", 11).replace(/\D/g, "");
  if (!/^\d{11}$/.test(value))
    return {
      ok: false,
      message: "Enter the 11-digit number.",
      errors: { idNumber: "11 digits" },
    };
  return act(
    (api) =>
      api.post("/api/v1/business/{businessId}/transfer-account", {
        path: { businessId },
        body: kind === "nin" ? { nin: value } : { bvn: value },
      }),
    "Your transfer account is ready.",
  );
}

export async function decideApproval(
  businessId: string,
  orderId: string,
  approve: boolean,
  reason: string,
): Promise<PayState> {
  if (!UUID.test(businessId) || !UUID.test(orderId))
    return { ok: false, message: "Unknown order." };
  const why = reason.trim().slice(0, 300);
  if (!approve && why.length < 3)
    return { ok: false, message: "Say why (the buyer sees it)." };
  let url: string | undefined;
  let state: PayState = {
    ok: true,
    message: approve ? "Approved." : "Rejected. The buyer has been told.",
  };
  const result = await act(async (api) => {
    const p = await api.post(
      "/api/v1/business/{businessId}/approvals/{orderId}",
      {
        path: { businessId, orderId },
        body: { approve, reason: why || undefined },
      },
    );
    if (approve) {
      url = safePaymentUrl(p.checkoutUrl, bff.config().apiUrl);
      state = {
        ok: true,
        transfer: p.transfer,
        message: p.message ?? "Approved.",
      };
    }
  }, "");
  if (!result.ok) return result;
  if (url) redirect(url);
  return state;
}

export async function inviteMember(
  businessId: string,
  _prev: ActionState & { link?: string },
  form: FormData,
): Promise<ActionState & { link?: string }> {
  if (!UUID.test(businessId))
    return { ok: false, message: "Unknown business." };
  const role = ROLES.find((r) => r === form.get("role")) ?? "buyer";
  const contact = text(form, "contact", 254);
  const phone = normaliseNigerianPhone(contact);
  const email =
    !phone && /^[^\s@]+@[^\s@]+\.[^\s@]+$/.test(contact) ? contact : undefined;
  if (!phone && !email)
    return {
      ok: false,
      message: "Enter a Nigerian phone number or an email.",
      errors: { contact: "Phone or email" },
    };
  const limit = text(form, "limit", 20);
  const approvalLimitKobo = limit ? nairaToKobo(limit) : undefined;
  if (limit && !approvalLimitKobo)
    return {
      ok: false,
      message: "Enter the limit in naira.",
      errors: { limit: "Enter an amount" },
    };
  let link: string | undefined;
  const r = await act(async (api) => {
    const inv = await api.post("/api/v1/business/{businessId}/team/invites", {
      path: { businessId },
      body: {
        role,
        phone: phone ?? undefined,
        email,
        approvalLimitKobo: approvalLimitKobo ?? undefined,
      },
    });
    link = inv.link;
  }, "Invitation sent.");
  return { ...r, link };
}

export async function setMember(
  businessId: string,
  userId: string,
  role: string,
  limitNaira: string,
): Promise<ActionState> {
  const r = ROLES.find((x) => x === role);
  if (!UUID.test(businessId) || !UUID.test(userId) || !r)
    return { ok: false, message: "Unknown member." };
  const approvalLimitKobo = limitNaira.trim()
    ? nairaToKobo(limitNaira)
    : undefined;
  if (limitNaira.trim() && !approvalLimitKobo)
    return { ok: false, message: "Enter the limit in naira." };
  return act(
    (api) =>
      api.put("/api/v1/business/{businessId}/team/members/{userId}", {
        path: { businessId, userId },
        body: { role: r, approvalLimitKobo: approvalLimitKobo ?? undefined },
      }),
    "Member updated.",
  );
}

export async function removeMember(
  businessId: string,
  userId: string,
): Promise<ActionState> {
  if (!UUID.test(businessId) || !UUID.test(userId))
    return { ok: false, message: "Unknown member." };
  return act(
    (api) =>
      api.delete("/api/v1/business/{businessId}/team/members/{userId}", {
        path: { businessId, userId },
      }),
    "Member removed.",
  );
}

export async function revokeInvite(
  businessId: string,
  inviteId: string,
): Promise<ActionState> {
  if (!UUID.test(businessId) || !UUID.test(inviteId))
    return { ok: false, message: "Unknown invite." };
  return act(
    (api) =>
      api.delete("/api/v1/business/{businessId}/team/invites/{inviteId}", {
        path: { businessId, inviteId },
      }),
    "Invitation cancelled.",
  );
}

export async function resendInvite(
  businessId: string,
  inviteId: string,
): Promise<ActionState> {
  if (!UUID.test(businessId) || !UUID.test(inviteId))
    return { ok: false, message: "Unknown invite." };
  return act(
    (api) =>
      api.post("/api/v1/business/{businessId}/team/invites/{inviteId}/resend", {
        path: { businessId, inviteId },
      }),
    "A new link was sent.",
  );
}

/** Joins a business from an invitation link (the account must match who it was sent to). */
export async function acceptInvite(token: string): Promise<ActionState> {
  const t = token.trim().slice(0, 200);
  if (t.length < 16)
    return { ok: false, message: "This invitation link isn’t complete." };
  let id = "";
  const r = await act(async (api) => {
    id = (
      await api.post("/api/v1/business-invites/accept", { body: { token: t } })
    ).id;
  }, "Welcome aboard.");
  if (r.ok && id) redirect(`/account/${id}`);
  return r;
}

/** A fresh idempotency key for a payment form (rendered into a hidden field). */
export async function newKey(): Promise<string> {
  return randomUUID();
}
