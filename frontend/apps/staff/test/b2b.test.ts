// End-to-end tests for the staff B2B and purchasing screens: pricing and sending a quote, the
// receivables view, and a purchase order from draft to goods received.
import assert from "node:assert/strict";
import { randomInt } from "node:crypto";
import { describe, test } from "node:test";

import { account, api, form, seed, textOf } from "@techshop/testing";

import { signIn } from "./helpers";

type Result = { ok: boolean; message: string; errors?: Record<string, string> };

/** A quote request from the seeded business buyer, through the API. */
async function requestedQuote() {
  const a = account("business_buyer");
  const login = await api.post("/api/v1/auth/password", {
    body: { identifier: a.email, password: a.password, audience: "wholesale" },
  });
  const r = await api.post("/api/v1/quotes", {
    headers: { Authorization: `Bearer ${login.tokens!.accessToken}` },
    body: {
      businessId: seed().extra.businessId,
      deliveryState: "LA",
      lines: [
        {
          listingId: seed().extra.tierListingId,
          description: "Office laptops",
          quantity: 3,
        },
      ],
    },
  });
  return r.quoteNumber!;
}

describe(
  "staff B2B",
  { skip: !seed().extra.businessId && "seed has no business" },
  () => {
    test("a B2B manager claims, prices and sends a quote", async () => {
      const number = await requestedQuote();
      const page = `/b2b/quotes/${number}`;
      const b = await signIn("b2b_manager", "/b2b");
      const list = await b.get("/b2b?tab=quotes");
      assert.equal(list.status, 200);
      assert.ok(list.html.includes(number), "request in the queue");

      assert.equal((await b.get(page)).status, 200);
      const claim = await b.action<Result>(
        "/b2b/quotes/[number]",
        "claimQuote",
        [number],
        { url: page },
      );
      assert.equal(claim.value.ok, true, claim.value.message);

      const until = new Date(Date.now() + 7 * 86_400_000)
        .toISOString()
        .slice(0, 10);
      const line = {
        lineCount: "1",
        "line.0.listingId": seed().extra.tierListingId,
        "line.0.quantity": "3",
        "line.0.description": "Office laptops",
      };
      const bad = await b.action<Result>(
        "/b2b/quotes/[number]",
        "priceQuote",
        [
          number,
          {},
          form({ ...line, "line.0.price": "abc", validUntil: until }),
        ],
        { url: page },
      );
      assert.equal(bad.value.ok, false);
      assert.ok(bad.value.errors?.["line.0.price"]);
      const priced = await b.action<Result>(
        "/b2b/quotes/[number]",
        "priceQuote",
        [
          number,
          {},
          form({
            ...line,
            "line.0.price": "250,000",
            deliveryFee: "0",
            validUntil: until,
            staffNote: "Bulk price",
          }),
        ],
        { url: page },
      );
      assert.equal(priced.value.ok, true, priced.value.message);
      const sent = await b.action<Result>(
        "/b2b/quotes/[number]",
        "sendQuote",
        [number],
        { url: page },
      );
      assert.equal(sent.value.ok, true, sent.value.message);
      assert.match(textOf((await b.get(page)).html), /Sent/);
    });

    test("finance sees receivables and the business page", async () => {
      const b = await signIn("finance_manager", "/b2b");
      const r = await b.get("/b2b?tab=receivables");
      assert.equal(r.status, 200);
      const biz = await b.get(`/b2b/businesses/${seed().extra.businessId}`);
      assert.equal(biz.status, 200);
      assert.match(textOf(biz.html), /Credit/);
    });
  },
);

describe("staff purchasing", () => {
  test("a warehouse lead adds a supplier, raises a small order and receives the goods", async () => {
    const b = await signIn("warehouse_lead", "/purchasing");
    assert.equal((await b.get("/purchasing")).status, 200);
    const name = `Kano Gadget Traders ${randomInt(10_000, 99_999)}`;
    const noName = await b.action<Result>(
      "/purchasing",
      "createSupplier",
      [{}, form({ name: "" })],
      { url: "/purchasing?tab=suppliers" },
    );
    assert.equal(noName.value.ok, false);
    const added = await b.action<Result>(
      "/purchasing",
      "createSupplier",
      [{}, form({ name, contactName: "Musa Bello", phone: "0803 123 4777" })],
      {
        url: "/purchasing?tab=suppliers",
      },
    );
    assert.equal(added.value.ok, true, added.value.message);

    const suppliersPage = await b.get("/purchasing?tab=suppliers");
    assert.ok(suppliersPage.html.includes(name), "supplier listed");

    const newPage = await b.get("/purchasing/new");
    assert.equal(newPage.status, 200);
    const found = await b.action<{ id: string; sku: string }[]>(
      "/purchasing/new",
      "findVariants",
      ["P21"],
      { url: "/purchasing/new" },
    );
    const variant = found.value.find((v) => v.id === seed().extra.variant_p21);
    assert.ok(variant, `variant search: ${JSON.stringify(found.value)}`);

    const supplierId =
      /value="([0-9a-f-]{36})"[^>]*>[^<]*Kano Gadget Traders/.exec(
        newPage.html,
      )?.[1];
    assert.ok(supplierId, "supplier offered on the new order page");
    const created = await b.action<Result>(
      "/purchasing/new",
      "createOrder",
      [
        {
          supplierId,
          warehouseId: seed().extra.warehouseIkejaId,
          lines: [
            {
              variantId: variant.id,
              condition: "new",
              quantity: 4,
              unitCostKobo: 1_500_000,
            },
          ],
        },
      ],
      { url: "/purchasing/new" },
    );
    const number = /\/purchasing\/(PO-\d+)$/.exec(created.redirect ?? "")?.[1];
    assert.ok(number, JSON.stringify(created.value ?? created.redirect));
    const page = `/purchasing/${number}`;

    const submitted = await b.action<Result>(
      "/purchasing/[number]",
      "submitOrder",
      [number],
      { url: page },
    );
    assert.equal(submitted.value.ok, true, submitted.value.message);
    const detail = await b.get(page);
    const lineId = /name="qty\.([0-9a-f-]{36})"/.exec(detail.html)?.[1];
    assert.ok(lineId, "receive form shows the line");
    const tooMany = await b.action<Result>(
      "/purchasing/[number]",
      "receiveGoods",
      [number, {}, form({ [`qty.${lineId}`]: "5" })],
      { url: page },
    );
    assert.equal(tooMany.value.ok, false, "can't receive more than ordered");
    const got = await b.action<Result>(
      "/purchasing/[number]",
      "receiveGoods",
      [number, {}, form({ [`qty.${lineId}`]: "4" })],
      { url: page },
    );
    assert.equal(got.value.ok, true, got.value.message);
    assert.match(textOf((await b.get(page)).html), /Received/);
  });
});
