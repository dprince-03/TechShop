"use client";

import { useState, useTransition } from "react";

import type { StaffResult } from "@/lib/actions";

import { createOrder, findVariants, type DraftLine } from "../actions";

type Found = { id: string; sku: string; name: string; serialised: boolean };
type Line = Found & {
  condition: DraftLine["condition"];
  quantity: string;
  cost: string;
};

const toKobo = (raw: string) => {
  const n = Number(raw.replace(/[,\s₦]/g, ""));
  return Number.isFinite(n) && n > 0 ? Math.round(n * 100) : NaN;
};
const naira = new Intl.NumberFormat("en-NG", {
  style: "currency",
  currency: "NGN",
});

/** Supplier, warehouse and lines; products are found by SKU or name. */
export function NewOrderForm({
  suppliers,
  warehouses,
}: {
  suppliers: { id: string; name: string }[];
  warehouses: { id: string; name: string }[];
}) {
  const [supplierId, setSupplierId] = useState(suppliers[0]?.id ?? "");
  const [warehouseId, setWarehouseId] = useState(warehouses[0]?.id ?? "");
  const [expectedOn, setExpectedOn] = useState("");
  const [notes, setNotes] = useState("");
  const [q, setQ] = useState("");
  const [found, setFound] = useState<Found[]>([]);
  const [lines, setLines] = useState<Line[]>([]);
  const [result, setResult] = useState<StaffResult | null>(null);
  const [pending, start] = useTransition();

  const total = lines.reduce(
    (t, l) => t + (Number(l.quantity) || 0) * (toKobo(l.cost) || 0),
    0,
  );
  const update = (i: number, patch: Partial<Line>) =>
    setLines((ls) => ls.map((l, j) => (j === i ? { ...l, ...patch } : l)));

  return (
    <div className="stack stack--lg">
      {result && !result.ok ? (
        <p className="alert alert--error" role="alert">
          {result.message}
        </p>
      ) : null}
      <div className="grid" style={{ ["--grid-min" as string]: "13rem" }}>
        <label className="field">
          <span className="field__label">Supplier</span>
          <select
            className="input"
            value={supplierId}
            onChange={(e) => setSupplierId(e.target.value)}
          >
            {suppliers.map((s) => (
              <option key={s.id} value={s.id}>
                {s.name}
              </option>
            ))}
          </select>
        </label>
        <label className="field">
          <span className="field__label">Deliver to</span>
          <select
            className="input"
            value={warehouseId}
            onChange={(e) => setWarehouseId(e.target.value)}
          >
            {warehouses.map((w) => (
              <option key={w.id} value={w.id}>
                {w.name}
              </option>
            ))}
          </select>
        </label>
        <label className="field">
          <span className="field__label">Expected on (optional)</span>
          <input
            className="input"
            type="date"
            value={expectedOn}
            onChange={(e) => setExpectedOn(e.target.value)}
          />
        </label>
      </div>

      <section className="card stack" aria-labelledby="add-title">
        <h2 id="add-title" className="text-xl">
          Add products
        </h2>
        <form
          role="search"
          className="cluster"
          onSubmit={(e) => {
            e.preventDefault();
            start(async () => setFound(await findVariants(q)));
          }}
        >
          <label className="field">
            <span className="field__label">SKU or product name</span>
            <input
              className="input"
              value={q}
              minLength={2}
              onChange={(e) => setQ(e.target.value)}
            />
          </label>
          <button
            className="btn btn--secondary btn--sm"
            disabled={pending || q.trim().length < 2}
          >
            Find
          </button>
        </form>
        {found.length ? (
          <ul className="stack stack--sm" aria-label="Search results">
            {found.map((v) => (
              <li key={v.id} className="cluster cluster--between">
                <span>
                  {v.name} <span className="text-muted text-sm">{v.sku}</span>
                  {v.serialised ? (
                    <span className="badge badge--outline">Serialised</span>
                  ) : null}
                </span>
                <button
                  type="button"
                  className="btn btn--ghost btn--sm"
                  disabled={lines.some(
                    (l) => l.id === v.id && l.condition === "new",
                  )}
                  onClick={() =>
                    setLines((ls) => [
                      ...ls,
                      { ...v, condition: "new", quantity: "1", cost: "" },
                    ])
                  }
                >
                  Add
                </button>
              </li>
            ))}
          </ul>
        ) : null}
      </section>

      {lines.length ? (
        <section className="stack" aria-labelledby="lines-title">
          <h2 id="lines-title" className="text-xl">
            Lines
          </h2>
          {lines.map((l, i) => (
            <fieldset key={`${l.id}-${i}`} className="card stack stack--sm">
              <legend className="text-sm">
                <strong>{l.name}</strong>{" "}
                <span className="text-muted">{l.sku}</span>
              </legend>
              <div
                className="grid"
                style={{ ["--grid-min" as string]: "10rem" }}
              >
                <label className="field">
                  <span className="field__label">Condition</span>
                  <select
                    className="input"
                    value={l.condition}
                    onChange={(e) =>
                      update(i, {
                        condition: e.target.value as Line["condition"],
                      })
                    }
                  >
                    <option value="new">New</option>
                    <option value="uk_used">UK-used</option>
                    <option value="refurbished">Refurbished</option>
                    <option value="open_box">Open box</option>
                  </select>
                </label>
                <label className="field">
                  <span className="field__label">Quantity</span>
                  <input
                    className="input"
                    inputMode="numeric"
                    value={l.quantity}
                    onChange={(e) => update(i, { quantity: e.target.value })}
                  />
                </label>
                <label className="field">
                  <span className="field__label">Unit cost (₦, VAT incl.)</span>
                  <input
                    className="input"
                    inputMode="decimal"
                    value={l.cost}
                    onChange={(e) => update(i, { cost: e.target.value })}
                  />
                </label>
              </div>
              <button
                type="button"
                className="btn btn--ghost btn--sm"
                onClick={() => setLines((ls) => ls.filter((_, j) => j !== i))}
              >
                Remove
              </button>
            </fieldset>
          ))}
          <p className="tabular-nums">
            Total <strong>{naira.format(total / 100)}</strong>
            <span className="text-muted text-sm">
              {" "}
              · large orders go to finance for approval when submitted
            </span>
          </p>
        </section>
      ) : null}

      <label className="field">
        <span className="field__label">Notes (optional)</span>
        <input
          className="input"
          maxLength={500}
          value={notes}
          onChange={(e) => setNotes(e.target.value)}
        />
      </label>
      <div>
        <button
          type="button"
          className="btn btn--inverse"
          disabled={pending || !lines.length}
          onClick={() =>
            start(async () =>
              setResult(
                await createOrder({
                  supplierId,
                  warehouseId,
                  expectedOn,
                  notes,
                  lines: lines.map((l) => ({
                    variantId: l.id,
                    condition: l.condition,
                    quantity: Number(l.quantity),
                    unitCostKobo: toKobo(l.cost),
                  })),
                }),
              ),
            )
          }
        >
          {pending ? "Saving…" : "Save draft"}
        </button>
      </div>
    </div>
  );
}
