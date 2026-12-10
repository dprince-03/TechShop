// End-to-end tests for the wholesale business account: real pages and Server Actions over HTTP
// against `next dev` (WHOLESALE_URL) and the seeded local API (API_URL, SEED_FILE).
import assert from "node:assert/strict";
import { randomInt, randomUUID } from "node:crypto";
import path from "node:path";
import { describe, test } from "node:test";
import { fileURLToPath } from "node:url";

import {
  account,
  api,
  form,
  latestCode,
  peekCode,
  seed,
  staffToken,
  textOf,
  WebClient,
} from "@techshop/testing";

const APP_DIR = path.join(path.dirname(fileURLToPath(import.meta.url)), "..");
const BASE = process.env.WHOLESALE_URL ?? "http://localhost:4103";
const browser = () => new WebClient(BASE, APP_DIR);
const biz = () => seed().extra.businessId;
const authed = (token: string) => ({
  headers: { Authorization: `Bearer ${token}` },
});

/** Signs a seeded business member in with email and password through the real sign-in action. */
async function signIn(role: string, next = "/account") {
  const b = browser();
  const a = account(role);
  await b.get(`/business/sign-in?next=${encodeURIComponent(next)}`);
  const r = await b.action<{ step: string }>(
    "/business/sign-in",
    "signInStep",
    [
      { step: "start" },
      form({
        intent: "password",
        identifier: a.email,
        password: a.password,
        next,
      }),
    ],
  );
  assert.equal(r.redirect, next, JSON.stringify(r.value));
  return b;
}

/** A new person signing in by phone code (creates their login on first use). */
async function signUpByPhone(next: string) {
  const b = browser();
  const phone = `+23480${randomInt(10_000_000, 99_999_999)}`;
  await b.get(`/business/sign-in?next=${encodeURIComponent(next)}`);
  const before = await peekCode(phone);
  const s1 = await b.action<{ step: string }>(
    "/business/sign-in",
    "signInStep",
    [{ step: "start" }, form({ intent: "request-code", phone, next })],
  );
  assert.equal(s1.value.step, "code");
  const code = await latestCode(phone, before);
  const s2 = await b.action<{ step: string }>(
    "/business/sign-in",
    "signInStep",
    [{ step: "code" }, form({ intent: "verify-code", code, next })],
  );
  if (s2.redirect) return b;
  assert.equal(s2.value.step, "profile", JSON.stringify(s2.value));
  const s3 = await b.action<{ step: string }>(
    "/business/sign-in",
    "signInStep",
    [
      s2.value,
      form({ intent: "profile", firstName: "Funke", lastName: "Akin", next }),
    ],
  );
  assert.equal(s3.redirect, next, JSON.stringify(s3.value));
  return b;
}

/** A quote for the seeded business that staff have priced and sent (through the API). */
async function sentQuote(
  buyerToken: string,
  quantity: number,
  unitPriceKobo: number,
) {
  const listing = seed().extra.tierListingId;
  const mgr = await staffToken("b2b_manager");
  const r = await api.post("/api/v1/quotes", {
    ...authed(buyerToken),
    body: {
      businessId: biz(),
      deliveryState: "LA",
      lines: [{ listingId: listing, description: "Office laptops", quantity }],
    },
  });
  const number = r.quoteNumber!;
  const validUntil = new Date(Date.now() + 7 * 86_400_000)
    .toISOString()
    .slice(0, 10);
  await api.put("/api/v1/staff/b2b/quotes/{number}/pricing", {
    ...authed(mgr),
    path: { number },
    body: {
      lines: [
        {
          listingId: listing,
          description: "Office laptops",
          quantity,
          unitPriceKobo,
        },
      ],
      deliveryFeeKobo: 0,
      validUntil,
      staffNote: "Bulk price",
    },
  });
  await api.post("/api/v1/staff/b2b/quotes/{number}/send", {
    ...authed(mgr),
    path: { number },
  });
  return number;
}

async function passwordToken(role: string) {
  const a = account(role);
  const r = await api.post("/api/v1/auth/password", {
    body: { identifier: a.email, password: a.password, audience: "wholesale" },
  });
  assert.ok(r.tokens, `${role}: ${r.status}`);
  return r.tokens.accessToken;
}

describe(
  "wholesale business account",
  { skip: !biz() && "seed has no business" },
  () => {
    test("account pages need a session and send people to the business sign-in", async () => {
      const page = await browser().get("/account");
      assert.match(page.url, /\/business\/sign-in\?next=%2Faccount$/);
      assert.match(textOf(page.html), /Business sign in/);
    });

    test("a buyer sees the business, its sections, and can't see the team page controls", async () => {
      const b = await signIn("business_buyer");
      const list = await b.get("/account");
      assert.equal(list.status, 200);
      assert.ok(list.html.includes(`/account/${biz()}`), "business listed");
      for (const section of [
        "",
        "/quotes",
        "/invoices",
        "/payments",
        "/approvals",
        "/credit",
      ]) {
        const p = await b.get(`/account/${biz()}${section}`);
        assert.equal(p.status, 200, section);
      }
      const team = await b.get(`/account/${biz()}/team`);
      assert.doesNotMatch(textOf(team.html), /Invite a colleague/);
      assert.equal(
        (await b.get(`/account/${randomUUID()}`)).status,
        404,
        "someone else's business",
      );
      assert.equal(
        (await b.get(`/account/${biz()}/invoices/INV-999999999`)).status,
        404,
        "unknown invoice",
      );
      assert.equal(
        (await b.get(`/account/${biz()}/invoices/INV-999999999/pdf`)).status,
        404,
        "unknown invoice PDF",
      );
    });

    test("quote requests: members send for their business, anyone else gives contact details", async () => {
      const b = await signIn("business_buyer", "/quote");
      const mine = await b.action<{
        ok: boolean;
        quoteNumber?: string;
        message: string;
      }>("/quote", "requestQuote", [
        {},
        form({
          businessId: biz(),
          "item.0": "25 x 24-inch monitors",
          "qty.0": "25",
          deliveryState: "LA",
          needsVatInvoice: "on",
        }),
      ]);
      assert.ok(
        mine.value.ok && /^QT-\d+$/.test(mine.value.quoteNumber ?? ""),
        JSON.stringify(mine.value),
      );
      const list = await b.get(`/account/${biz()}/quotes`);
      assert.ok(
        list.html.includes(mine.value.quoteNumber!),
        "request listed under the business",
      );

      const anon = browser();
      await anon.get("/quote");
      const missing = await anon.action<{
        ok: boolean;
        errors?: Record<string, string>;
      }>("/quote", "requestQuote", [
        {},
        form({ "item.0": "10 tablets", "qty.0": "10" }),
      ]);
      assert.equal(missing.value.ok, false);
      assert.ok(
        missing.value.errors?.companyName && missing.value.errors?.contactPhone,
      );
      const pub = await anon.action<{ ok: boolean; quoteNumber?: string }>(
        "/quote",
        "requestQuote",
        [
          {},
          form({
            "item.0": "10 tablets",
            "qty.0": "10",
            companyName: "Bright Minds School",
            contactName: "Ngozi Eze",
            contactPhone: "0803 123 4500",
          }),
        ],
      );
      assert.ok(
        pub.value.ok && pub.value.quoteNumber,
        JSON.stringify(pub.value),
      );
    });

    test("a buyer accepts a sent quote below their limit and goes to payment", async () => {
      const b = await signIn("business_buyer");
      const number = await sentQuote(
        await passwordToken("business_buyer"),
        1,
        20_000_000,
      );
      const page = await b.get(`/account/${biz()}/quotes/${number}`);
      assert.match(textOf(page.html), /Accept this quote/);
      const url = `/account/${biz()}/quotes/${number}`;
      const bad = await b.action<{
        ok: boolean;
        errors?: Record<string, string>;
      }>(
        "/account/[id]/quotes/[number]",
        "acceptQuote",
        [
          biz(),
          number,
          {},
          form({
            key: randomUUID(),
            provider: "paystack",
            addressId: "new",
            recipientName: "S",
          }),
        ],
        { url },
      );
      assert.equal(bad.value.ok, false);
      assert.ok(
        bad.value.errors?.phone && bad.value.errors?.stateCode,
        JSON.stringify(bad.value),
      );
      const placed = await b.action<{ ok: boolean; message: string }>(
        "/account/[id]/quotes/[number]",
        "acceptQuote",
        [
          biz(),
          number,
          {},
          form({
            key: randomUUID(),
            provider: "paystack",
            addressId: "new",
            recipientName: "Stores Officer",
            phone: "0803 123 4590",
            line1: "3 Allen Avenue",
            city: "Ikeja",
            stateCode: "LA",
          }),
        ],
        { url },
      );
      assert.ok(
        placed.redirect?.includes("/dev/pay/") || placed.value?.ok,
        JSON.stringify(placed.value ?? placed.redirect),
      );
      const after = await b.get(url);
      assert.doesNotMatch(textOf(after.html), /Accept this quote/);
    });

    test("an order above the buyer's limit waits; the approver approves it from the approvals page", async () => {
      const buyer = await signIn("business_buyer");
      const number = await sentQuote(
        await passwordToken("business_buyer"),
        2,
        30_000_000,
      );
      const url = `/account/${biz()}/quotes/${number}`;
      await buyer.get(url);
      const placed = await buyer.action<{ ok: boolean; message: string }>(
        "/account/[id]/quotes/[number]",
        "acceptQuote",
        [
          biz(),
          number,
          {},
          form({
            key: randomUUID(),
            provider: "paystack",
            addressId: "new",
            recipientName: "Stores Officer",
            phone: "0803 123 4590",
            line1: "3 Allen Avenue",
            city: "Ikeja",
            stateCode: "LA",
          }),
        ],
        { url },
      );
      assert.match(
        placed.value.message,
        /waiting for an approver/,
        JSON.stringify(placed.value),
      );
      const pending = await api.get("/api/v1/business/{businessId}/approvals", {
        ...authed(await passwordToken("business_approver")),
        path: { businessId: biz() },
        query: { status: "pending" },
      });
      const order = (pending ?? []).find(
        (a) => a.totalKobo === 60_000_000 && a.status === "pending",
      );
      assert.ok(order, "pending approval");
      const ap = await signIn(
        "business_approver",
        `/account/${biz()}/approvals`,
      );
      const page = await ap.get(`/account/${biz()}/approvals`);
      assert.ok(page.html.includes(order.orderNumber));
      const noReason = await ap.action<{ ok: boolean }>(
        "/account/[id]/approvals",
        "decideApproval",
        [biz(), order.orderId, false, ""],
        { url: `/account/${biz()}/approvals` },
      );
      assert.equal(noReason.value.ok, false, "rejecting needs a reason");
      const ok = await ap.action<{ ok: boolean; message: string }>(
        "/account/[id]/approvals",
        "decideApproval",
        [biz(), order.orderId, true, ""],
        {
          url: `/account/${biz()}/approvals`,
        },
      );
      assert.ok(
        ok.redirect?.includes("/dev/pay/") || ok.value?.ok,
        JSON.stringify(ok.value ?? ok.redirect),
      );
    });

    test("a new person registers a business and becomes its admin", async () => {
      const b = await signUpByPhone("/business/register");
      const page = await b.get("/business/register");
      assert.match(textOf(page.html), /Register business/);
      const bad = await b.action<{
        ok: boolean;
        errors?: Record<string, string>;
      }>("/business/register", "registerBusiness", [
        {},
        form({ legalName: "X" }),
      ]);
      assert.equal(bad.value.ok, false);
      assert.ok(
        bad.value.errors?.type &&
          bad.value.errors?.stateCode &&
          bad.value.errors?.rcNumber &&
          bad.value.errors?.email,
      );
      const name = `Akin Ventures ${randomInt(1000, 9999)} Ltd`;
      const r = await b.action("/business/register", "registerBusiness", [
        {},
        form({
          legalName: name,
          rcNumber: `RC${randomInt(1_000_000, 9_999_999)}`,
          email: "accounts@akinventures.example",
          type: "office_sme",
          phone: "0803 555 0101",
          addressLine: "12 Admiralty Way",
          city: "Lekki",
          stateCode: "LA",
          sizeBand: "11-50",
        }),
      ]);
      assert.match(
        r.redirect ?? "",
        /^\/account\/[0-9a-f-]{36}\?registered=1$/,
        JSON.stringify(r.value),
      );
      const home = await b.get(r.redirect!);
      const text = textOf(home.html);
      assert.match(text, /Waiting for verification/);
      assert.ok(text.includes(name));
      const team = await b.get(r.redirect!.replace("?registered=1", "/team"));
      assert.match(
        textOf(team.html),
        /Invite a colleague/,
        "the registrant is the admin",
      );
    });
  },
);

type CartResult = { ok: boolean; message: string; signIn?: boolean };
type CheckoutResult = {
  ok: boolean;
  message: string;
  confirm?: { priceHash: string; totalKobo: number };
  addressId?: string;
};

// The shop reads the API's wholesale channel: TechShop's own stock and prices only.
describe(
  "wholesale shop",
  {
    skip: !seed().extra.tierProductSlug && "seed has no TechShop tier product",
  },
  () => {
    const slug = () => seed().extra.tierProductSlug;
    const listing = () => seed().extra.tierListingId;

    test("pages show live TechShop stock, never other sellers' or sample data", async () => {
      const b = browser();
      const home = textOf((await b.get("/")).html);
      assert.doesNotMatch(home, /sample data/i);
      const laptops = await b.get("/c/laptops");
      assert.equal(laptops.status, 200);
      assert.doesNotMatch(laptops.html, /href="\/p\/kestrel-air-13"/);
      assert.equal((await b.get("/p/kestrel-air-13")).status, 404);
      assert.equal((await b.get("/c/no-such-category")).status, 404);
    });

    test("quantity breaks show to a verified business buyer only", async () => {
      const guest = textOf((await browser().get(`/p/${slug()}`)).html);
      assert.match(guest, /Members of a verified business see quantity/);
      assert.doesNotMatch(guest, /Your trade prices/);
      const b = await signIn("business_buyer", `/p/${slug()}`);
      assert.match(
        textOf((await b.get(`/p/${slug()}`)).html),
        /Your trade prices/,
      );
    });

    test("the cart needs a sign-in", async () => {
      const b = browser();
      await b.get(`/p/${slug()}`);
      const r = await b.action<CartResult>(
        "/p/[slug]",
        "addToCart",
        [listing(), 1],
        { url: `/p/${slug()}` },
      );
      assert.equal(r.value.ok, false);
      assert.equal(r.value.signIn, true);
    });

    test("a business buyer can't order for themselves, and checks out for the business", async () => {
      const b = await signIn("business_buyer", `/p/${slug()}`);
      const token = await passwordToken("business_buyer");
      // Start from an empty wholesale cart (adding accumulates across runs).
      const before = await api.get("/api/v1/cart", authed(token));
      for (const l of before.lines ?? [])
        await api.delete("/api/v1/cart/items/{id}", {
          ...authed(token),
          path: { id: l.cartItemId },
        });
      const prices = await api.get("/api/v1/trade-prices", {
        ...authed(token),
        query: { listings: [listing()] },
      });
      const firstBreak = prices.tiers?.[0]?.minQuantity ?? 0;
      assert.ok(firstBreak > 0 && firstBreak <= 50, "a reachable first break");
      const added = await b.action<CartResult>(
        "/p/[slug]",
        "addToCart",
        [listing(), firstBreak],
        { url: `/p/${slug()}` },
      );
      assert.equal(added.value.ok, true, added.value.message);
      assert.match(textOf((await b.get("/cart")).html), /trade price/);
      const page = await b.get("/checkout");
      assert.match(textOf(page.html), /Order for/);
      const shownTotal = Number(
        /name="shownTotal" value="(\d+)"/.exec(page.html)?.[1],
      );
      assert.ok(shownTotal > 0, "the checkout carries the total shown");
      const address = {
        addressId: "new",
        recipientName: "Stores Officer",
        phone: "0803 123 4591",
        line1: "5 Bank Road",
        city: "Kano",
        stateCode: "KN",
      };
      const personal = await b.action<CheckoutResult>(
        "/checkout",
        "placeCartOrder",
        [
          {},
          form({
            key: randomUUID(),
            provider: "paystack",
            shownTotal: String(shownTotal),
            ...address,
          }),
        ],
      );
      assert.equal(personal.value.ok, false);
      assert.match(personal.value.message, /Choose your business/);
      // Delivery to Kano reprices the order: confirm the new total, then it's placed.
      let fields: Record<string, string> = {
        key: randomUUID(),
        businessId: biz(),
        provider: "paystack",
        shownTotal: String(shownTotal),
        ...address,
        addressId: personal.value.addressId ?? "new",
      };
      let placed = await b.action<CheckoutResult>(
        "/checkout",
        "placeCartOrder",
        [{}, form(fields)],
      );
      if (placed.value?.confirm) {
        fields = {
          ...fields,
          addressId: placed.value.addressId!,
          shownTotal: String(placed.value.confirm.totalKobo),
          confirmHash: placed.value.confirm.priceHash,
        };
        placed = await b.action<CheckoutResult>("/checkout", "placeCartOrder", [
          {},
          form(fields),
        ]);
      }
      assert.ok(
        placed.redirect?.includes("/dev/pay/") || placed.value?.ok,
        JSON.stringify(placed.value ?? placed.redirect),
      );
      assert.match(textOf((await b.get("/cart")).html), /Your cart is empty/);
    });
  },
);
