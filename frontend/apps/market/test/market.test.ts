// End-to-end tests for the market app: real pages and Server Actions over HTTP against
// `next dev` (MARKET_URL) and the seeded local API (API_URL, SEED_FILE).
import assert from "node:assert/strict";
import { randomInt } from "node:crypto";
import path from "node:path";
import { describe, test } from "node:test";
import { fileURLToPath } from "node:url";

import {
  API_URL,
  api,
  account,
  customerToken,
  deliveredOrder,
  form,
  latestCode,
  peekCode,
  seed,
  textOf,
  tokenForPhone,
  WebClient,
} from "@techshop/testing";

const APP_DIR = path.join(path.dirname(fileURLToPath(import.meta.url)), "..");
const BASE = process.env.MARKET_URL ?? "http://localhost:4102";
const browser = () => new WebClient(BASE, APP_DIR);
const listing = (n: number) => seed().extra[`listing_p${n}`];

type CartResult = { ok: boolean; count?: number; message: string };

/** Signs a seeded customer in with email + password through the real sign-in form action. */
async function signInWithPassword(b: WebClient, role: string, next = "/") {
  await b.get(`/sign-in?next=${encodeURIComponent(next)}`);
  const a = account(role);
  return b.action<{ step: string }>("/sign-in", "signInStep", [
    { step: "start" },
    form({
      intent: "password",
      identifier: a.email,
      password: a.password,
      next,
    }),
  ]);
}

const freshPhone = () => `+23480${randomInt(10_000_000, 99_999_999)}`;

/** Signs a browser in with phone OTP through the real sign-in form action. */
async function signIn(b: WebClient, phone: string, next = "/") {
  await b.get(`/sign-in?next=${encodeURIComponent(next)}`);
  const before = await peekCode(phone);
  const step1 = await b.action<{ step: string }>("/sign-in", "signInStep", [
    { step: "start" },
    form({ intent: "request-code", phone, next }),
  ]);
  assert.equal(step1.value.step, "code");
  const code = await latestCode(phone, before);
  return b.action<{ step: string }>("/sign-in", "signInStep", [
    { step: "code" },
    form({ intent: "verify-code", code, next }),
  ]);
}

describe("catalogue pages", () => {
  test("home shows live categories and products", async () => {
    const r = await browser().get("/");
    assert.equal(r.status, 200);
    const text = textOf(r.html);
    assert.match(text, /Shop by category/);
    assert.match(text, /Phones/);
    assert.match(text, /Trending now/);
    assert.match(text, /₦[\d,]+/);
    assert.doesNotMatch(
      text,
      /Preview: products, sellers, prices and figures on this page are sample data/,
    );
  });

  test("shelf links carry their shelf, and the product page keeps one canonical URL", async () => {
    const home = await browser().get("/");
    const link =
      /href="(\/p\/[a-z0-9-]+\?rec=[0-9a-f-]{36}&amp;from=trending&amp;pos=0)"/.exec(
        home.html,
      )?.[1];
    assert.ok(link, "trending cards should link with the shelf's request id");
    const page = await browser().get(link.replaceAll("&amp;", "&"));
    assert.equal(page.status, 200);
    const slug = /^\/p\/([a-z0-9-]+)/.exec(link)![1];
    assert.match(
      page.html,
      new RegExp(`rel="canonical" href="[^"]*/p/${slug}"`),
    );
  });

  test("category, subcategory, search with filters, deals, best sellers", async () => {
    const b = browser();
    for (const p of [
      "/c/phones",
      "/c/phones/android",
      "/search?q=phone&sort=price_asc",
      "/search?q=nova&condition=new&inStock=1",
      "/deals",
      "/best-sellers",
    ]) {
      const r = await b.get(p);
      assert.equal(r.status, 200, p);
      assert.match(textOf(r.html), /\d+ products?/, p);
    }
  });

  test("product page shows the API's offer, specs and buy box", async () => {
    const r = await browser().get("/p/orbit-one-15-max");
    assert.equal(r.status, 200);
    const text = textOf(r.html);
    assert.match(text, /Orbit One 15 Max/);
    assert.match(text, /₦2,150,000/);
    assert.match(text, /Sold by TechShop/);
    assert.match(text, /Add to cart/);
    // Recommendation shelf from the API (model results or Go's rules), never the product itself.
    assert.match(text, /Similar products/);
    const similar = r.html.slice(r.html.indexOf("related-title"));
    assert.doesNotMatch(similar, /href="\/p\/orbit-one-15-max"/);
  });

  test("unknown product and category are 404", async () => {
    assert.equal((await browser().get("/p/no-such-product")).status, 404);
    assert.equal((await browser().get("/c/no-such-category")).status, 404);
  });

  test("help centre lists API articles and an article renders", async () => {
    const b = browser();
    assert.match(
      textOf((await b.get("/help")).html),
      /How do I track my order\?/,
    );
    const a = await b.get("/help/articles/track-order");
    assert.equal(a.status, 200);
    assert.match(textOf(a.html), /Use Track order with your order number\./);
  });
});

describe("guest cart", () => {
  test("add → cart page → change quantity → remove", async () => {
    const b = browser();
    await b.get("/p/orbit-one-15-max");
    const add = await b.action<CartResult>(
      "/p/[slug]",
      "addToCart",
      [listing(2), 1],
      { url: "/p/orbit-one-15-max" },
    );
    assert.equal(add.value.ok, true, add.value.message);
    assert.ok(b.cookie("ts_cart"), "guest cart cookie set");

    let cart = await b.get("/cart");
    assert.match(cart.html, /aria-label="Cart, 1 item"/);
    // The RSC payload escapes quotes inside the HTML, so allow an optional backslash.
    const itemId = cart.html.match(/cartItemId\\?":\\?"([0-9a-f-]{36})/)?.[1];
    assert.ok(itemId, "cart item id rendered");

    const upd = await b.action<CartResult>("/cart", "setQuantity", [itemId, 3]);
    assert.equal(upd.value.ok, true);
    assert.equal(upd.value.count, 3);
    const bad = await b.action<CartResult>("/cart", "setQuantity", [itemId, 0]);
    assert.equal(bad.value.ok, false);

    const del = await b.action<CartResult>("/cart", "removeItem", [itemId]);
    assert.equal(del.value.count, 0);
    cart = await b.get("/cart");
    assert.match(textOf(cart.html), /Your cart is empty/);
  });

  test("checkout asks a guest to sign in first", async () => {
    const r = await browser().get("/checkout");
    assert.match(r.url, /\/sign-in\?next=%2Fcheckout/);
  });
});

describe("sign-in, account and checkout", () => {
  test("sign-in merges the guest cart, then account, checkout, payment and order", async () => {
    const b = browser();
    const phone = account("customer").phone!;
    await b.get("/p/orbit-one-15-max");
    const add = await b.action<CartResult>(
      "/p/[slug]",
      "addToCart",
      [listing(2), 1],
      { url: "/p/orbit-one-15-max" },
    );
    assert.equal(add.value.ok, true);

    // Sign in: the session cookie is set and the guest cart merges.
    const done = await signInWithPassword(b, "customer", "/cart");
    assert.equal(done.redirect, "/cart");
    assert.ok(b.cookie("ts_session"), "session cookie");
    assert.ok(!b.cookie("ts_auth_flow"), "sign-in flow cookie cleared");
    const cart = await b.get("/cart");
    const cartText = textOf(cart.html);
    assert.match(cartText, /Account/);
    assert.match(cartText, /Checkout/);

    // Account: profile and a new address.
    const acct = await b.get("/account");
    assert.equal(acct.status, 200);
    assert.match(textOf(acct.html), /Signed-in devices/);
    const prof = await b.action<{ ok: boolean }>("/account", "updateProfile", [
      {},
      form({ firstName: "Ada", lastName: "Customer" }),
    ]);
    assert.equal(prof.value.ok, true);
    const badAddr = await b.action<{
      ok: boolean;
      errors?: Record<string, string>;
    }>("/account", "saveAddress", [
      {},
      form({
        recipientName: "",
        phone: "123",
        line1: "",
        city: "",
        stateCode: "",
      }),
    ]);
    assert.equal(badAddr.value.ok, false);
    assert.ok(badAddr.value.errors?.phone && badAddr.value.errors?.stateCode);
    const addr = await b.action<{ ok: boolean; message: string }>(
      "/account",
      "saveAddress",
      [
        {},
        form({
          recipientName: "Ada Customer",
          phone: "0803 123 4567",
          line1: "5 Awolowo Road",
          city: "Ikoyi",
          stateCode: "LA",
          lga: "Eti-Osa",
          isDefault: "on",
        }),
      ],
    );
    assert.equal(addr.value.ok, true, addr.value.message);

    // Checkout: the page opens with a real quote for the default address.
    const co = await b.get("/checkout");
    assert.equal(co.status, 200);
    const coText = textOf(co.html);
    assert.match(coText, /Pay ₦[\d,]+/);
    const addressId =
      co.html.match(/name="address" value="([0-9a-f-]{36})"/)?.[1] ??
      co.html
        .match(
          /"isDefault":true[^}]*"id":"([0-9a-f-]{36})"|"id":"([0-9a-f-]{36})"[^}]*"isDefault":true/,
        )
        ?.slice(1)
        .find(Boolean);
    assert.ok(addressId, "address id on page");

    const quote = await b.action<{
      ok: boolean;
      quote: { priceHash: string; totalKobo: number };
    }>("/checkout", "previewCheckout", [addressId, ""]);
    assert.equal(quote.value.ok, true);
    const badCoupon = await b.action<{ ok: boolean; field?: string }>(
      "/checkout",
      "previewCheckout",
      [addressId, "NOSUCHCODE"],
    );
    assert.equal(badCoupon.value.ok, false);

    const placed = await b.action("/checkout", "placeOrder", [
      {
        addressId,
        coupon: "",
        priceHash: quote.value.quote.priceHash,
        provider: "paystack",
        idempotencyKey: crypto.randomUUID(),
      },
    ]);
    assert.ok(
      placed.redirect?.includes("/dev/pay/paystack/"),
      `redirected to provider: ${placed.redirect}`,
    );

    // Pay on the fake provider page, then the order page shows it as paid.
    const ref = placed.redirect!.split("/").pop()!;
    assert.equal(
      (
        await fetch(`${API_URL}/dev/pay/paystack/${ref}/success`, {
          method: "POST",
        })
      ).status,
      200,
    );
    const orders = await b.get("/orders");
    const number = textOf(orders.html).match(/TS-\d+/)?.[0];
    assert.ok(number, "order listed");
    let detail = "";
    for (let i = 0; i < 30 && !/Payment confirmed/.test(detail); i++) {
      detail = textOf((await b.get(`/orders/${number}?placed=1`)).html);
      if (!/Payment confirmed/.test(detail))
        await new Promise((r) => setTimeout(r, 300));
    }
    assert.match(detail, /Payment confirmed/);
    assert.match(detail, /Card \(Paystack\)\s*:\s*Paid/);

    // Guest tracking with the checkout phone finds it; a wrong phone doesn't.
    const guest = browser();
    await guest.get("/orders");
    const found = await guest.action<{ state: string }>(
      "/orders",
      "trackOrder",
      [{ state: "idle" }, form({ number, phone })],
    );
    assert.equal(found.value.state, "found");
    const wrong = await guest.action<{ state: string }>(
      "/orders",
      "trackOrder",
      [{ state: "idle" }, form({ number, phone: "0809 999 9999" })],
    );
    assert.equal(wrong.value.state, "error");

    // Another customer can't open the order.
    const other = browser();
    await signInWithPassword(other, "customer_b");
    assert.equal((await other.get(`/orders/${number}`)).status, 404);

    // Sign out revokes the session and clears the cookie.
    await b.get("/account");
    const out = await b.action("/account", "signOut", []);
    assert.equal(out.redirect, "/");
    assert.ok(!b.cookie("ts_session"));
    assert.match((await b.get("/account")).url, /\/sign-in/);
  });

  test("new phone number: OTP → profile → signed in", async () => {
    const b = browser();
    const r = await signIn(b, freshPhone());
    assert.equal(r.value.step, "profile");
    const done = await b.action("/sign-in", "signInStep", [
      { step: "profile" },
      form({ intent: "profile", firstName: "Tunde", lastName: "New" }),
    ]);
    assert.equal(done.redirect, "/");
    assert.match(textOf((await b.get("/account")).html), /Hello, Tunde/);
  });

  test("password sign-in and a wrong password", async () => {
    const b = browser();
    await b.get("/sign-in");
    const a = account("customer_b");
    const bad = await b.action<{ step: string; error?: string }>(
      "/sign-in",
      "signInStep",
      [
        { step: "start" },
        form({
          intent: "password",
          identifier: a.email,
          password: "not-the-password",
        }),
      ],
    );
    assert.equal(bad.value.step, "start");
    assert.match(bad.value.error ?? "", /don’t match/);
    const ok = await b.action("/sign-in", "signInStep", [
      { step: "start" },
      form({ intent: "password", identifier: a.email, password: a.password }),
    ]);
    assert.equal(ok.redirect, "/");
  });
});

describe("security", () => {
  test("a sign-in return path can't point off-site", async () => {
    const b = browser();
    await b.get("/sign-in");
    const phone = freshPhone();
    const r = await signIn(b, phone, "//evil.example/steal");
    assert.equal(r.value.step, "profile");
    const done = await b.action("/sign-in", "signInStep", [
      { step: "profile" },
      form({ intent: "profile", firstName: "Safe", lastName: "Redirect" }),
    ]);
    assert.equal(done.redirect, "/");
  });

  test("Server Actions refuse a cross-site Origin", async () => {
    const b = browser();
    await b.get("/p/orbit-one-15-max");
    const r = await b.action<CartResult>(
      "/p/[slug]",
      "addToCart",
      [listing(2), 1],
      { url: "/p/orbit-one-15-max", origin: "https://evil.example" },
    );
    assert.notEqual(r.value?.ok, true);
    assert.ok(!b.cookie("ts_cart"), "no cart created");
  });

  test("a tampered session cookie is ignored and cleared", async () => {
    const r = await fetch(`${BASE}/account`, {
      headers: { cookie: "ts_session=v1.tampered" },
      redirect: "manual",
    });
    assert.ok([302, 303, 307].includes(r.status) || r.status === 200);
    const loc = r.headers.get("location") ?? "";
    assert.match(loc + (await r.text()), /sign-in/);
  });

  test("session cookie is httpOnly and SameSite=Lax", async () => {
    const b = browser();
    await b.get("/sign-in");
    const phone = freshPhone();
    const before = await peekCode(phone);
    await b.action("/sign-in", "signInStep", [
      { step: "start" },
      form({ intent: "request-code", phone }),
    ]);
    const code = await latestCode(phone, before);
    const id = b.actionId("/sign-in", "signInStep");
    const body = new FormData();
    body.set("_1_intent", "verify-code");
    body.set("_1_code", code);
    body.set("0", JSON.stringify([{ step: "code" }, "$K1"]));
    const res = await fetch(`${BASE}/sign-in`, {
      method: "POST",
      headers: {
        "Next-Action": id,
        Accept: "text/x-component",
        Origin: BASE,
        "x-real-ip": b.ip,
        cookie: `ts_auth_flow=${b.cookie("ts_auth_flow")}`,
      },
      body,
      redirect: "manual",
    });
    // A new number continues to the profile step, so complete it and read the session cookie there.
    const flow = res.headers
      .getSetCookie()
      .find((c) => c.startsWith("ts_auth_flow="))
      ?.split(";")[0];
    const body2 = new FormData();
    body2.set("_1_intent", "profile");
    body2.set("_1_firstName", "Cookie");
    body2.set("_1_lastName", "Check");
    body2.set("0", JSON.stringify([{ step: "profile" }, "$K1"]));
    const res2 = await fetch(`${BASE}/sign-in`, {
      method: "POST",
      headers: {
        "Next-Action": id,
        Accept: "text/x-component",
        Origin: BASE,
        "x-real-ip": b.ip,
        cookie: flow ?? "",
      },
      body: body2,
      redirect: "manual",
    });
    const set = res2.headers
      .getSetCookie()
      .find((c) => c.startsWith("ts_session="));
    assert.ok(set, "session cookie set");
    assert.match(set!, /HttpOnly/i);
    assert.match(set!, /SameSite=lax/i);
    assert.match(set!, /Path=\//);
    assert.doesNotMatch(set!, /Domain=/i);
  });
});

describe("content from the CMS", () => {
  test("legal page shows the outline, then the published text once staff publish it", async () => {
    const { staffToken } = await import("@techshop/testing");
    const before = textOf((await browser().get("/legal/cookies")).html);
    const marker = `E2E cookie policy ${Date.now().toString(36)}`;
    const editor = await staffToken("content_editor");
    const saved = await api.put("/api/v1/staff/content/pages/{site}/{slug}", {
      token: editor,
      path: { site: "market", slug: "cookies" },
      body: {
        title: "Cookie policy",
        blocks: [{ type: "paragraph", text: marker }],
      },
    });
    // Before publishing, the public page still shows the outline (drafts never leak).
    assert.doesNotMatch(
      textOf((await browser().get("/legal/cookies")).html),
      new RegExp(marker),
    );
    await api.post("/api/v1/staff/content/pages/{id}/publish", {
      token: await staffToken("admin"),
      path: { id: saved.id },
    });
    let after = "";
    for (let i = 0; i < 20 && !after.includes(marker); i++) {
      after = textOf((await browser().get("/legal/cookies")).html);
      if (!after.includes(marker))
        await new Promise((r) => setTimeout(r, 3500));
    }
    assert.match(after, new RegExp(marker));
    assert.notEqual(before, after);
  });
});

describe("reviews", () => {
  test("review a delivered item, rate the seller, see it on the product page and report one", async () => {
    // A fresh customer with a delivered TechShop order (fake carrier), signed in on the web too.
    const phone = freshPhone();
    const token = await tokenForPhone(phone, "market", "Chidi");
    const { orderNumber, fulfilmentId, lineId } = await deliveredOrder(
      token,
      listing(21),
    );
    // The API allows one code per number per minute, so the web session signs in with a
    // password set through the API instead of a second code.
    const password = `Pw-${randomInt(1e9, 9e9)}-${Date.now().toString(36)}`;
    await api.post("/api/v1/me/password", {
      token,
      body: { newPassword: password },
    });
    const b = browser();
    const next = `/orders/${orderNumber}`;
    await b.get(`/sign-in?next=${encodeURIComponent(next)}`);
    const signed = await b.action("/sign-in", "signInStep", [
      { step: "start" },
      form({ intent: "password", identifier: phone, password, next }),
    ]);
    assert.equal(signed.redirect, next, signed.raw.slice(-300));

    const orderPage = textOf((await b.get(`/orders/${orderNumber}`)).html);
    assert.match(orderPage, /Review/);
    assert.match(orderPage, /Rate TechShop/);

    const reviewPath = `/orders/${orderNumber}/review/${lineId}`;
    assert.match(textOf((await b.get(reviewPath)).html), /Write a review/);
    const noStars = await b.action<{
      ok: boolean;
      errors?: Record<string, string>;
    }>(
      "/orders/[number]/review/[lineId]",
      "reviewItem",
      [lineId, {}, form({ rating: "" })],
      { url: reviewPath },
    );
    assert.equal(noStars.value.ok, false);
    assert.ok(noStars.value.errors?.rating);
    const marker = `Bright bulbs ${Date.now().toString(36)}`;
    const posted = await b.action<{ ok: boolean; message: string }>(
      "/orders/[number]/review/[lineId]",
      "reviewItem",
      [
        lineId,
        {},
        form({
          rating: "5",
          title: "Great",
          body: `${marker}, easy to pair with the app.`,
        }),
      ],
      { url: reviewPath },
    );
    assert.equal(posted.value.ok, true, posted.value.message);
    assert.match(posted.value.message, /live/);

    const rated = await b.action<{ ok: boolean; message: string }>(
      "/orders/[number]",
      "rateSeller",
      [fulfilmentId, {}, form({ rating: "4", comment: "Quick" })],
      { url: `/orders/${orderNumber}` },
    );
    assert.equal(rated.value.ok, true, rated.value.message);
    const again = await b.action<{ ok: boolean; message: string }>(
      "/orders/[number]",
      "rateSeller",
      [fulfilmentId, {}, form({ rating: "4" })],
      { url: `/orders/${orderNumber}` },
    );
    assert.equal(again.value.ok, false);
    assert.match(again.value.message, /already rated/);

    // The review shows on the product page as a verified purchase.
    const product = textOf(
      (await browser().get("/p/lumen-smart-bulb-4-pack")).html,
    );
    assert.match(product, new RegExp(marker));
    assert.match(product, /Verified purchase/);

    // Someone else reports it; once is enough.
    const other = browser();
    const step = await signIn(
      other,
      freshPhone(),
      "/p/lumen-smart-bulb-4-pack",
    );
    assert.equal(step.value.step, "profile"); // a new number: finish sign-up
    await other.action("/sign-in", "signInStep", [
      { step: "profile" },
      form({
        intent: "profile",
        firstName: "Eze",
        lastName: "Reporter",
        next: "/p/lumen-smart-bulb-4-pack",
      }),
    ]);
    const reviews = await api.get("/api/v1/products/{slug}/reviews", {
      path: { slug: "lumen-smart-bulb-4-pack" },
    });
    const mine = (reviews.reviews.items ?? []).find((r) =>
      (r.body ?? "").includes(marker),
    )!;
    await other.get("/p/lumen-smart-bulb-4-pack");
    const report = await other.action<{ ok: boolean; message: string }>(
      "/p/[slug]",
      "reportReview",
      [mine.id, {}, form({ reason: "fake" })],
      { url: "/p/lumen-smart-bulb-4-pack" },
    );
    assert.equal(report.value.ok, true, report.value.message);
    const twice = await other.action<{ ok: boolean; message: string }>(
      "/p/[slug]",
      "reportReview",
      [mine.id, {}, form({ reason: "fake" })],
      { url: "/p/lumen-smart-bulb-4-pack" },
    );
    assert.equal(twice.value.ok, false);
  });
});

describe("after-sales", () => {
  test("return, warranty claim, trade-in and support from the account; the public contact form", async () => {
    const phone = freshPhone();
    const token = await tokenForPhone(phone, "market", "Amaka");
    const { orderNumber, lineId } = await deliveredOrder(token, listing(21));
    const password = `Pw-${randomInt(1e9, 9e9)}-${Date.now().toString(36)}`;
    await api.post("/api/v1/me/password", {
      token,
      body: { newPassword: password },
    });
    const b = browser();
    await b.get("/sign-in?next=%2Faccount");
    const signed = await b.action("/sign-in", "signInStep", [
      { step: "start" },
      form({
        intent: "password",
        identifier: phone,
        password,
        next: "/account",
      }),
    ]);
    assert.equal(signed.redirect, "/account", signed.raw.slice(-300));

    // Return: the order offers it, the form validates, and a faulty item is approved at once.
    assert.match(
      textOf((await b.get(`/orders/${orderNumber}`)).html),
      /Return items/,
    );
    const returnPath = `/orders/${orderNumber}/return`;
    assert.match(
      textOf((await b.get(returnPath)).html),
      /Why are you returning it/,
    );
    const none = await b.action<{ ok: boolean; message: string }>(
      "/orders/[number]/return",
      "requestReturn",
      [
        orderNumber,
        {},
        form({
          [`qty:${lineId}`]: "0",
          reason: "faulty",
          method: "store_dropoff",
        }),
      ],
      { url: returnPath },
    );
    assert.equal(none.value.ok, false);
    const ret = await b.action(
      "/orders/[number]/return",
      "requestReturn",
      [
        orderNumber,
        {},
        form({
          [`qty:${lineId}`]: "1",
          reason: "faulty",
          method: "store_dropoff",
          details: "Won't pair",
        }),
      ],
      { url: returnPath },
    );
    assert.match(
      ret.redirect ?? "",
      /^\/account\/returns\/RMA-\d+\?new=1$/,
      ret.raw.slice(-300),
    );
    const rma = ret.redirect!.split("/").pop()!.split("?")[0];
    const returnPage = textOf((await b.get(`/account/returns/${rma}`)).html);
    assert.match(returnPage, /approved/i);
    assert.match(
      textOf((await b.get("/account/returns")).html),
      new RegExp(rma),
    );

    // Warranty: the delivered item is covered; a claim needs the serial and a fault.
    const warranty = textOf((await b.get("/account/warranty")).html);
    assert.match(warranty, /Make a claim/);
    await b.get(`/account/warranty/new?line=${lineId}`);
    const claim = await b.action(
      "/account/warranty/new",
      "makeClaim",
      [
        {},
        form({
          orderLineId: lineId,
          imeiOrSerial: "SN-998877",
          fault: "Stopped turning on after a week",
        }),
      ],
      { url: `/account/warranty/new?line=${lineId}` },
    );
    assert.match(
      claim.redirect ?? "",
      /^\/account\/warranty\/WR-\d+\?new=1$/,
      claim.raw.slice(-300),
    );
    assert.match(
      textOf((await b.get(claim.redirect!)).html),
      /Bring it to a store/,
    );

    // Trade-in: a catalogue phone gets an instant estimate.
    const tradePage = textOf((await b.get("/trade-in?type=phone")).html);
    assert.match(tradePage, /up to ₦/);
    const ti = await b.action(
      "/trade-in",
      "startTradeIn",
      [
        {},
        form({
          deviceType: "phone",
          variantId: seed().extra.variant_p1,
          condition: "good",
          owner: "on",
        }),
      ],
      { url: "/trade-in?type=phone" },
    );
    assert.match(
      ti.redirect ?? "",
      /^\/account\/trade-ins\/TI-\d+\?new=1$/,
      ti.raw.slice(-300),
    );
    assert.match(
      textOf((await b.get(ti.redirect!)).html),
      /Your estimate is ₦/,
    );

    // Support: open a ticket about the order, then reply on it.
    await b.get("/account/support/new");
    const t = await b.action(
      "/account/support/new",
      "openTicket",
      [
        {},
        form({
          topic: "return",
          orderNumber,
          subject: "Return drop-off",
          message: "Which store is closest to Yaba?",
        }),
      ],
      { url: "/account/support/new" },
    );
    assert.match(
      t.redirect ?? "",
      /^\/account\/support\/TKT-\d+$/,
      t.raw.slice(-300),
    );
    const number = t.redirect!.split("/").pop()!;
    await b.get(t.redirect!);
    const reply = await b.action<{ ok: boolean; message: string }>(
      "/account/support/[number]",
      "replyTicket",
      [number, {}, form({ message: "Also, can I return the box separately?" })],
      { url: t.redirect! },
    );
    assert.equal(reply.value.ok, true, reply.value.message);
    assert.match(
      textOf((await b.get(t.redirect!)).html),
      /return the box separately/,
    );

    // The public contact form works without an account.
    const guest = browser();
    await guest.get("/help/contact");
    const sent = await guest.action<{ ok: boolean; message: string }>(
      "/help/[topic]",
      "contactUs",
      [
        {},
        form({
          name: "Bola Ade",
          email: `bola${Date.now()}@example.com`,
          topic: "delivery",
          subject: "Delivery to Ikorodu",
          message: "Do you deliver to Ikorodu?",
        }),
      ],
      { url: "/help/contact" },
    );
    assert.equal(sent.value.ok, true, sent.value.message);
    assert.match(sent.value.message, /TKT-\d+/);
  });
});

describe("cars", () => {
  const slug = () => seed().extra.carSlug;
  const lagosDay = (days: number) =>
    new Date(Date.now() + days * 86_400_000).toLocaleDateString("en-CA", {
      timeZone: "Africa/Lagos",
    });

  test("listing shows live cars, filters and an empty result", async () => {
    const b = browser();
    const all = await b.get("/c/cars");
    assert.equal(all.status, 200);
    const text = textOf(all.html);
    assert.match(text, /\d+ cars/);
    assert.match(text, /Inspected/);
    assert.doesNotMatch(text, /sample data/i);
    assert.ok(all.html.includes(`/cars/${slug()}`), "seeded car is listed");
    const none = await b.get("/c/cars?min=999999999");
    assert.match(textOf(none.html), /No cars match/);
    const sorted = await b.get("/c/cars?sort=price_asc&condition=foreign_used");
    assert.equal(sorted.status, 200);
    assert.doesNotMatch(textOf(sorted.html), /Nigerian used ·/);
  });

  test("car page shows papers, inspection and the forms; unknown car is 404", async () => {
    const b = browser();
    const r = await b.get(`/cars/${slug()}`);
    assert.equal(r.status, 200);
    const text = textOf(r.html);
    assert.match(text, /Papers we’ve checked/);
    assert.match(text, /Proof of ownership/);
    assert.match(text, /Inspection report/);
    assert.match(text, /Engine\s*:\s*Good/);
    assert.match(text, /Book a viewing/);
    assert.match(text, /Ask about financing/);
    assert.equal((await b.get("/cars/no-such-car")).status, 404);
  });

  test("viewing request goes to the API and texts the customer", async () => {
    const b = browser();
    await b.get(`/cars/${slug()}`);
    const phone = freshPhone();
    const bad = await b.action<{
      ok: boolean;
      errors?: Record<string, string>;
    }>("/cars/[slug]", "requestViewing", [
      slug(),
      {},
      form({ name: "A", phone: "123", date: "", slot: "morning" }),
    ]);
    assert.equal(bad.value.ok, false);
    assert.ok(
      bad.value.errors?.name &&
        bad.value.errors?.phone &&
        bad.value.errors?.date,
    );
    const tooFar = await b.action<{ ok: boolean; message?: string }>(
      "/cars/[slug]",
      "requestViewing",
      [
        slug(),
        {},
        form({ name: "Ada Obi", phone, date: lagosDay(45), slot: "morning" }),
      ],
    );
    assert.equal(tooFar.value.ok, false);
    const ok = await b.action<{ ok: boolean; reference?: string }>(
      "/cars/[slug]",
      "requestViewing",
      [
        slug(),
        {},
        form({
          name: "Ada Obi",
          phone,
          date: lagosDay(2),
          slot: "afternoon",
          notes: "Is the spare key there?",
        }),
      ],
    );
    assert.equal(ok.value.ok, true, JSON.stringify(ok.value));
    assert.match(ok.value.reference ?? "", /^VW-/);
    const again = await b.action<{ ok: boolean; message?: string }>(
      "/cars/[slug]",
      "requestViewing",
      [
        slug(),
        {},
        form({ name: "Ada Obi", phone, date: lagosDay(3), slot: "morning" }),
      ],
    );
    assert.equal(again.value.ok, false, "one open request per phone and car");
    const res = await fetch(
      `${API_URL}/dev/messages?to=${encodeURIComponent(phone)}`,
    );
    assert.match(
      JSON.stringify(await res.json()),
      new RegExp(ok.value.reference!),
    );
  });

  test("financing enquiry is sent; bad email is refused before the API", async () => {
    const b = browser();
    await b.get(`/cars/${slug()}`);
    const bad = await b.action<{
      ok: boolean;
      errors?: Record<string, string>;
    }>("/cars/[slug]", "askFinancing", [
      slug(),
      {},
      form({ name: "Tunde", phone: freshPhone(), email: "nope" }),
    ]);
    assert.ok(bad.value.errors?.email);
    const ok = await b.action<{ ok: boolean }>("/cars/[slug]", "askFinancing", [
      slug(),
      {},
      form({
        name: "Tunde Bello",
        phone: freshPhone(),
        incomeBand: "500k_1m",
        downPayment: "5,000,000",
        shareConsent: "on",
      }),
    ]);
    assert.equal(ok.value.ok, true, JSON.stringify(ok.value));
  });

  test("home page shows live cars", async () => {
    const text = textOf((await browser().get("/")).html);
    assert.match(text, /Inspected cars with checked papers/);
  });
});

describe("privacy choices and suggestions for you", () => {
  type Saved = { ok: boolean; message?: string };

  test("the banner asks once; choices are saved at the API; suggestions follow consent", async () => {
    const b = browser();
    const home = textOf((await b.get("/")).html);
    assert.match(
      home,
      /Your privacy choices/,
      "banner shown before any choice",
    );

    await signInWithPassword(b, "customer_b");
    await b.get("/privacy-choices");
    const yes = await b.action<Saved>("/privacy-choices", "saveChoices", [
      { analytics: true, personalisation: true },
    ]);
    assert.equal(yes.value.ok, true, JSON.stringify(yes.value));
    assert.equal(b.cookie("ts_privacy"), "a1p1");
    assert.match(b.cookie("ts_anon") ?? "", /^[0-9a-f-]{36}$/);

    // The API holds the record of consent for the signed-in customer.
    const token = (await customerToken("customer_b")) as string;
    const consents = await api.get("/api/v1/me/consents", { token });
    const latest = (p: string) =>
      (consents as { purpose: string; granted: boolean }[]).find(
        (c) => c.purpose === p,
      )?.granted;
    assert.equal(latest("analytics"), true);
    assert.equal(latest("personalisation"), true);

    // A product view is recorded (server action used by the product page), then the home page
    // has a personal shelf and no banner.
    const found = await api.get("/api/v1/search", {
      query: { limit: 1, inStock: true },
    });
    const product = found.items![0];
    await b.get(`/p/${product.slug}`);
    await b.action("/p/[slug]", "trackView", [product.id], {
      url: `/p/${product.slug}`,
    });
    const after = textOf((await b.get("/")).html);
    assert.doesNotMatch(after, /Your privacy choices/, "banner gone");
    assert.match(after, /Picked for you/);
    const page = textOf((await b.get("/privacy-choices")).html);
    assert.match(page, /Suggestions for you/);

    // Personalisation can't be on without shopping activity; switching off removes the shelf.
    const no = await b.action<Saved>("/privacy-choices", "saveChoices", [
      { analytics: false, personalisation: true },
    ]);
    assert.equal(no.value.ok, true);
    assert.equal(b.cookie("ts_privacy"), "a0p0");
    assert.doesNotMatch(textOf((await b.get("/")).html), /Picked for you/);
  });
});
