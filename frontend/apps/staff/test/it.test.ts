// End-to-end tests for the IT screen: flags switch through the API, connected services show no
// secrets, the recommender section is there, and staff without it.flags can't open it.
import assert from "node:assert/strict";
import { describe, test } from "node:test";

import { textOf } from "@techshop/testing";

import { signIn } from "./helpers";

type Result = { ok: boolean; message: string };

describe("staff IT tools", () => {
  test("an admin sees flags, services and health, and can switch a flag", async () => {
    const admin = await signIn("admin", "/it");
    const r = await admin.get("/it");
    assert.equal(r.status, 200);
    const text = textOf(r.html);
    for (const s of [
      "Feature flags",
      "recs.live_service",
      "Connected services",
      "Paystack",
      "Recommender",
      "Failed jobs",
    ])
      assert.match(text, new RegExp(s.replace(".", "\\.")), s);
    assert.doesNotMatch(r.html, /dev-recs-token|postgres:\/\//);
    assert.doesNotMatch(text, /Switch off/, "the seeded flag starts off");

    const on = await admin.action<Result>("/it", "setFlag", [
      "recs.live_service",
      true,
    ]);
    assert.equal(on.value.ok, true, on.value.message);
    assert.match(textOf((await admin.get("/it")).html), /Switch off/);
    const off = await admin.action<Result>("/it", "setFlag", [
      "recs.live_service",
      false,
    ]);
    assert.equal(off.value.ok, true, off.value.message);

    const bad = await admin.action<Result>("/it", "setFlag", ["../x", true]);
    assert.equal(bad.value.ok, false);
  });

  test("staff without it.flags are turned away", async () => {
    const ops = await signIn("ops_manager", "/");
    const r = await ops.get("/it");
    assert.doesNotMatch(textOf(r.html), /Feature flags/);
  });
});
