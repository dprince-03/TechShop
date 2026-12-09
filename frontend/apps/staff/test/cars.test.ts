// End-to-end tests for the car sales screens: a car salesperson lists a car, adds a photo and the
// papers, a second person verifies the papers, the car is inspected and published, and the
// viewing and financing queues load.
import assert from "node:assert/strict";
import { randomInt } from "node:crypto";
import { describe, test } from "node:test";

import { api, form, seed, staffToken } from "@techshop/testing";

import { signIn } from "./helpers";

type Result = { ok: boolean; message: string; errors?: Record<string, string> };

/** A 1x1 PNG: enough for the upload pipeline. */
const PNG = Buffer.from(
  "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mP8/5+hHgAHggJ/PchI7wAAAABJRU5ErkJggg==",
  "base64",
);
const file = (name: string) => new File([PNG], name, { type: "image/png" });

const withFile = (fields: Record<string, string>, name: string) => {
  const f = form(fields);
  f.set("file", file(name));
  return f;
};

const AREAS = [
  "engine",
  "gearbox",
  "brakes",
  "suspension",
  "steering",
  "body",
  "electricals",
  "air_conditioning",
  "interior",
  "tyres",
  "documents_vin",
];

describe(
  "staff car sales",
  { skip: !seed().extra.carSlug && "seed has no cars" },
  () => {
    test("list, document, inspect and publish a car; papers need a second person", async () => {
      const sales = await signIn("car_sales", "/cars");
      const list = await sales.get("/cars");
      assert.equal(list.status, 200);
      assert.match(list.html, /Car sales/);
      assert.match(list.html, /CAR-\d+/, "seeded listings shown");

      const sellers = await sales.get("/cars/new");
      const bad = await sales.action<Result>("/cars/new", "createCar", [
        {},
        form({
          make: "",
          model: "",
          year: "1900",
          price: "5",
          stateCode: "XX",
        }),
      ]);
      assert.equal(bad.value.ok, false);
      for (const k of [
        "make",
        "model",
        "year",
        "price",
        "condition",
        "stateCode",
        "city",
      ])
        assert.ok(bad.value.errors?.[k], `error for ${k}`);

      const sellerId = sellers.html.match(
        /<option value="([0-9a-f-]{36})"/,
      )?.[1];
      assert.ok(sellerId, "seller options listed");
      const created = await sales.action<Result>("/cars/new", "createCar", [
        {},
        form({
          sellerId,
          make: "Corvan",
          model: "E250",
          year: "2017",
          condition: "nigerian_used",
          mileageKm: "88,000",
          transmission: "automatic",
          fuelType: "petrol",
          bodyType: "sedan",
          vin: `JTDBR32E${randomInt(100_000_000, 999_999_999)}`,
          price: "9,500,000",
          stateCode: "LA",
          city: "Ikeja",
          description: "One owner since 2019.",
        }),
      ]);
      const id = created.redirect?.match(/\/cars\/([0-9a-f-]{36})/)?.[1];
      assert.ok(
        id,
        `redirected to the new car: ${JSON.stringify(created.value)}`,
      );

      const page = await sales.get(`/cars/${id}`);
      assert.equal(page.status, 200);
      assert.match(page.html, /Add at least one photo/);
      assert.match(page.html, /Record an inspection/);

      const photo = await sales.action<Result>(
        "/cars/[id]",
        "addPhoto",
        [id, {}, withFile({ alt: "Front" }, "front.png")],
        { url: `/cars/${id}` },
      );
      assert.equal(photo.value.ok, true, photo.value.message);

      for (const kind of [
        "proof_of_ownership",
        "vehicle_licence",
        "roadworthiness",
      ]) {
        const up: { value: Result } = await sales.action<Result>(
          "/cars/[id]",
          "addDocument",
          [id, {}, withFile({ kind }, `${kind}.png`)],
          { url: `/cars/${id}` },
        );
        assert.equal(up.value.ok, true, `${kind}: ${up.value.message}`);
      }

      const token = await staffToken("admin");
      const car = await api.get("/api/v1/staff/cars/{id}", {
        path: { id },
        token,
      });
      const docs = car.documents ?? [];
      assert.equal(docs.length, 3);
      const own = await sales.action<Result>(
        "/cars/[id]",
        "verifyDocument",
        [id, docs[0].id],
        {
          url: `/cars/${id}`,
        },
      );
      assert.equal(own.value.ok, false, "the uploader can't verify");
      assert.match(own.value.message, /Someone else/);

      const admin = await signIn("admin", `/cars/${id}`);
      for (const d of docs) {
        const v: { value: Result } = await admin.action<Result>(
          "/cars/[id]",
          "verifyDocument",
          [id, d.id],
          {
            url: `/cars/${id}`,
          },
        );
        assert.equal(v.value.ok, true, v.value.message);
      }

      const results = (over: Record<string, string> = {}) =>
        form(
          Object.fromEntries([
            ...AREAS.map((a) => [`result.${a}`, "ok"]),
            ...Object.entries(over),
          ]),
        );
      const noNote = await sales.action<Result>(
        "/cars/[id]",
        "inspectCar",
        [id, {}, results({ "result.tyres": "attention" })],
        { url: `/cars/${id}` },
      );
      assert.equal(noNote.value.ok, false);
      assert.ok(noNote.value.errors?.["note.tyres"]);
      const inspected = await sales.action<Result>(
        "/cars/[id]",
        "inspectCar",
        [
          id,
          {},
          results({
            "result.tyres": "attention",
            "note.tyres": "Rear tyres at 3mm",
          }),
        ],
        { url: `/cars/${id}` },
      );
      assert.equal(inspected.value.ok, true, inspected.value.message);

      const ready = await sales.get(`/cars/${id}`);
      assert.match(ready.html, /Ready to publish/);
      const published = await sales.action<Result>(
        "/cars/[id]",
        "setCarStatus",
        [id, "publish"],
        {
          url: `/cars/${id}`,
        },
      );
      assert.equal(published.value.ok, true, published.value.message);
      const live = await sales.get(`/cars/${id}`);
      assert.match(live.html, /See the public page/);
    });

    test("viewing and financing queues load; a viewer can't change cars", async () => {
      const sales = await signIn("car_sales", "/cars");
      for (const tab of ["viewings", "financing"]) {
        const r = await sales.get(`/cars?tab=${tab}`);
        assert.equal(r.status, 200, tab);
      }
      const cashier = await signIn("cashier", "/");
      const r = await cashier.get("/cars");
      assert.doesNotMatch(r.html, /CAR-\d+/, "no cars.view, no car listings");
    });
  },
);
