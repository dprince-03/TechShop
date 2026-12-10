// End-to-end tests for the point-of-sale screens: a cashier opens a shift, scans and sells, prints
// the receipt; a store manager counts the drawer and closes the shift; a manager adds a till.
// Needs a fresh seed: the seeded phones can be sold once.
import assert from "node:assert/strict";
import { randomUUID } from "node:crypto";
import { describe, test } from "node:test";

import { form, seed } from "@techshop/testing";

import { signIn } from "./helpers";

type Result = { ok: boolean; message: string; errors?: Record<string, string> };
type Lookup =
  | { ok: true; items: { listingId: string; serialised: boolean }[] }
  | { ok: false; message: string };
type Sale = { ok: true; number: string } | { ok: false; message: string };

const x = () => seed().extra;

describe("staff POS", { skip: !x().posTill1Id && "seed has no tills" }, () => {
  test("a cashier sells at the till and a manager closes the shift", async () => {
    const cashier = await signIn("cashier", "/pos");
    const start = await cashier.get("/pos");
    assert.equal(start.status, 200);
    assert.ok(start.html.includes("Open shift"), "open-shift form shown");

    const bad = await cashier.action<Result>("/pos", "openShift", [
      {},
      form({ tillId: x().posTill1Id, float: "lots" }),
    ]);
    assert.equal(bad.value.ok, false);
    assert.ok(bad.value.errors?.float);
    const opened = await cashier.action<Result>("/pos", "openShift", [
      {},
      form({ tillId: x().posTill1Id, float: "20,000" }),
    ]);
    assert.equal(opened.value.ok, true, opened.value.message);

    const till = await cashier.get("/pos");
    assert.ok(till.html.includes("Till 1"), "till screen for the shift");
    assert.ok(till.html.includes("Complete sale"));

    const phone = await cashier.action<Lookup>("/pos", "lookup", [
      x().posImei4,
    ]);
    assert.equal(phone.value.ok, true, JSON.stringify(phone.value));
    const unknown = await cashier.action<Lookup>("/pos", "lookup", [
      "NOT-A-CODE",
    ]);
    assert.equal(unknown.value.ok, false);

    const short = await cashier.action<Sale>("/pos", "completeSale", [
      {
        key: randomUUID(),
        lines: [{ listingId: x().posSerialListingId, units: [x().posImei4] }],
        tender: "cash",
        tenderedKobo: 100,
      },
    ]);
    assert.equal(short.value.ok, false);
    const sale = await cashier.action<Sale>("/pos", "completeSale", [
      {
        key: randomUUID(),
        lines: [
          { listingId: x().posSerialListingId, units: [x().posImei4] },
          { listingId: x().posPlainListingId, quantity: 1 },
        ],
        tender: "cash",
        tenderedKobo: 500_000_000,
        customerPhone: "0803 123 4502",
      },
    ]);
    assert.equal(sale.value.ok, true, JSON.stringify(sale.value));
    const number = (sale.value as { number: string }).number;
    const receipt = await cashier.get(`/pos/receipts/${number}`);
    assert.equal(receipt.status, 200);
    assert.ok(receipt.html.includes(x().posImei4), "IMEI on the receipt");
    assert.ok(receipt.html.includes("Change"));

    const manager = await signIn("store_manager", "/pos/shifts");
    const open = await manager.get("/pos/shifts?status=open");
    assert.equal(open.status, 200);
    const id = open.html.match(/\/pos\/shifts\/([0-9a-f-]{36})/)?.[1];
    assert.ok(id, "open shift listed");
    const page = `/pos/shifts/${id}`;
    const before = await manager.get(page);
    assert.ok(before.html.includes("Cash counted"), "close form shown");
    assert.ok(!before.html.includes("Expected in the drawer"), "blind count");

    const closed = await manager.action<Result>(
      "/pos/shifts/[id]",
      "closeShift",
      [id, {}, form({ counted: "0", note: "Test count" })],
      { url: page },
    );
    assert.equal(closed.value.ok, true, closed.value.message);
    const after = await manager.get(page);
    assert.ok(after.html.includes("Expected in the drawer"));
    assert.ok(after.html.includes("Short by"), "shortage shown");
  });

  test("a store manager adds a till", async () => {
    const manager = await signIn("store_manager", "/pos/tills");
    assert.equal((await manager.get("/pos/tills")).status, 200);
    const bad = await manager.action<Result>("/pos/tills", "addTill", [
      {},
      form({ storeId: x().storeVIId, label: "" }),
    ]);
    assert.equal(bad.value.ok, false);
    const label = `Till ${Date.now() % 100000}`;
    const added = await manager.action<Result>("/pos/tills", "addTill", [
      {},
      form({ storeId: x().storeVIId, label }),
    ]);
    assert.equal(added.value.ok, true, added.value.message);
    const list = await manager.get("/pos/tills");
    assert.ok(list.html.includes(label));
  });
});
