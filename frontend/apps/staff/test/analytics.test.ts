// End-to-end tests for the analytics screen: live figures for analytics.view, a bad range falls
// back to the last 30 days, and staff without the permission can't open it.
import assert from "node:assert/strict";
import { describe, test } from "node:test";

import { textOf } from "@techshop/testing";

import { signIn } from "./helpers";

describe("staff analytics", () => {
  test("an operations manager sees sales, channels, top products and stock cover", async () => {
    const ops = await signIn("ops_manager", "/analytics");
    const r = await ops.get("/analytics");
    assert.equal(r.status, 200);
    const text = textOf(r.html);
    for (const s of [
      "Sales by day",
      "By channel",
      "Shopping funnel",
      "Top products",
      "Stock cover",
    ])
      assert.match(text, new RegExp(s), s);
    assert.match(text, /₦[\d,]+/);
    assert.doesNotMatch(text, /sample data/i);
    assert.match(text, /Market website/);

    const bad = await ops.get("/analytics?from=2026-12-10&to=2026-12-01");
    assert.match(textOf(bad.html), /Showing the last 30 days instead/);
  });

  test("staff without analytics.view are turned away", async () => {
    const cashier = await signIn("cashier", "/");
    const r = await cashier.get("/analytics");
    assert.doesNotMatch(textOf(r.html), /Sales by day/);
  });
});
