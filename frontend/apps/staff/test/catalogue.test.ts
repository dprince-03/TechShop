// End-to-end test for accessory compatibility: the catalogue team adds and removes accessories
// that fit a device, and the product page shows only what they verified.
import assert from "node:assert/strict";
import { describe, test } from "node:test";

import { api, form, staffToken, textOf } from "@techshop/testing";

import { signIn } from "./helpers";

type Result = { ok: boolean; message: string; errors?: Record<string, string> };

describe("staff catalogue: accessories that fit", () => {
  test("a catalogue editor adds an accessory, shoppers see it, then it's removed", async () => {
    const found = await api.get("/api/v1/search", {
      query: { inStock: true, limit: 30 },
    });
    const items = found.items ?? [];
    assert.ok(items.length >= 6, "need in-stock products");
    // From the end of the list, away from other tests' picks.
    const device = items[items.length - 3];
    const accessory = items[items.length - 4];
    const page = `/catalogue/${device.id}/fits`;

    const b = await signIn("catalog_editor", page);
    assert.match(
      textOf((await b.get(page)).html),
      /No accessories recorded yet/,
    );
    const bad = await b.action<Result>(
      "/catalogue/[id]/fits",
      "addCompatibility",
      [device.id, null, form({ accessorySlug: "Not a slug!" })],
      { url: page },
    );
    assert.ok(bad.value.errors?.accessorySlug, JSON.stringify(bad.value));
    const added = await b.action<Result>(
      "/catalogue/[id]/fits",
      "addCompatibility",
      [device.id, null, form({ accessorySlug: accessory.slug })],
      { url: page },
    );
    assert.equal(added.value.ok, true, added.value.message);
    const listed = textOf((await b.get(page)).html);
    assert.match(listed, new RegExp(accessory.name));
    assert.match(listed, /Verified/);

    const detail = await api.get("/api/v1/products/{slug}", {
      path: { slug: device.slug },
    });
    assert.deepEqual(
      (detail.accessoriesThatFit ?? []).map((a) => a.slug),
      [accessory.slug],
    );

    const token = await staffToken("catalog_editor");
    const list = await api.get(
      "/api/v1/staff/catalog/products/{id}/compatibility",
      {
        path: { id: device.id },
        headers: { Authorization: `Bearer ${token}` },
      },
    );
    const pairId = list.pairs?.[0]?.id;
    assert.ok(pairId, "the pair is listed");
    const removed = await b.action<Result>(
      "/catalogue/[id]/fits",
      "removeCompatibility",
      [device.id, pairId],
      { url: page },
    );
    assert.equal(removed.value.ok, true, removed.value.message);
    assert.match(
      textOf((await b.get(page)).html),
      /No accessories recorded yet/,
    );
  });
});
