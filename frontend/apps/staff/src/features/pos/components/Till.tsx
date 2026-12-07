"use client";

import { useRouter } from "next/navigation";
import { useRef, useState, useTransition } from "react";

import { formatKobo } from "@techshop/api-client";

import { completeSale, lookup, type PosItem } from "../actions";

import styles from "./Till.module.css";

type Entry = { item: PosItem; quantity: number; units: string[] };

const toKobo = (raw: string) => {
  const n = Number(raw.replace(/[,\s₦]/g, ""));
  return Number.isFinite(n) && n >= 0 ? Math.round(n * 100) : NaN;
};
const count = (e: Entry) => (e.item.serialised ? e.units.length : e.quantity);
const condition = (c: string) =>
  ({
    new: "New",
    uk_used: "UK used",
    refurbished: "Refurbished",
    open_box: "Open box",
  })[c] ?? c;

/**
 * The till: scan or type a code to add it to the basket, then take cash or a card payment on the
 * store terminal. Prices come from the server; this screen only shows them.
 */
export function Till() {
  const router = useRouter();
  const scanRef = useRef<HTMLInputElement>(null);
  const key = useRef<string>(crypto.randomUUID());
  const [code, setCode] = useState("");
  const [basket, setBasket] = useState<Entry[]>([]);
  const [choices, setChoices] = useState<PosItem[]>([]);
  const [scanMessage, setScanMessage] = useState("");
  const [tender, setTender] = useState<"cash" | "card_terminal">("cash");
  const [cash, setCash] = useState("");
  const [slip, setSlip] = useState("");
  const [phone, setPhone] = useState("");
  const [error, setError] = useState("");
  const [scanning, startScan] = useTransition();
  const [paying, startPay] = useTransition();

  const total = basket.reduce((t, e) => t + e.item.priceKobo * count(e), 0);
  const tendered = toKobo(cash);
  const change =
    tender === "cash" && cash && !Number.isNaN(tendered)
      ? tendered - total
      : null;

  const add = (item: PosItem) => {
    setChoices([]);
    setBasket((b) => {
      const i = b.findIndex((e) => e.item.listingId === item.listingId);
      const unit = item.unit;
      if (unit && b.some((e) => e.units.includes(unit))) {
        setScanMessage(`${unit} is already in the basket.`);
        return b;
      }
      if (item.serialised && !unit) {
        setScanMessage(
          `Scan the IMEI or serial number of the ${item.productName} itself.`,
        );
        return b;
      }
      const inBasket = i >= 0 ? count(b[i]) : 0;
      if (!unit && inBasket >= item.inStore) {
        setScanMessage(
          `Only ${item.inStore} of ${item.productName} in this store.`,
        );
        return b;
      }
      setScanMessage(`Added ${item.productName}.`);
      if (i < 0)
        return [
          ...b,
          { item, quantity: unit ? 0 : 1, units: unit ? [unit] : [] },
        ];
      const next = [...b];
      next[i] = unit
        ? { ...next[i], units: [...next[i].units, unit] }
        : { ...next[i], quantity: next[i].quantity + 1 };
      return next;
    });
    scanRef.current?.focus();
  };

  const scan = (e: React.FormEvent) => {
    e.preventDefault();
    const c = code.trim();
    if (!c) return;
    startScan(async () => {
      const r = await lookup(c);
      setCode("");
      if (!r.ok) {
        setScanMessage(r.message);
        scanRef.current?.focus();
        return;
      }
      if (r.items.length === 1) add(r.items[0]);
      else {
        setChoices(r.items);
        setScanMessage("This product is on sale in more than one condition.");
      }
    });
  };

  const setQuantity = (listingId: string, q: number) =>
    setBasket((b) =>
      b.map((e) =>
        e.item.listingId === listingId
          ? { ...e, quantity: Math.max(1, Math.min(q, e.item.inStore)) }
          : e,
      ),
    );
  const removeUnit = (listingId: string, unit: string) =>
    setBasket((b) =>
      b
        .map((e) =>
          e.item.listingId === listingId
            ? { ...e, units: e.units.filter((u) => u !== unit) }
            : e,
        )
        .filter((e) => count(e) > 0),
    );
  const remove = (listingId: string) =>
    setBasket((b) => b.filter((e) => e.item.listingId !== listingId));

  const blocker =
    basket.length === 0
      ? "Scan an item to start."
      : tender === "cash" && (Number.isNaN(tendered) || !cash)
        ? "Enter the cash handed over."
        : tender === "cash" && change !== null && change < 0
          ? "The cash handed over is less than the total."
          : tender === "card_terminal" && slip.trim().length < 6
            ? "Enter the reference printed on the card slip."
            : "";

  const pay = (e: React.FormEvent) => {
    e.preventDefault();
    if (blocker) {
      setError(blocker);
      return;
    }
    setError("");
    startPay(async () => {
      const r = await completeSale({
        key: key.current,
        lines: basket.map((x) =>
          x.item.serialised
            ? { listingId: x.item.listingId, units: x.units }
            : { listingId: x.item.listingId, quantity: x.quantity },
        ),
        tender,
        tenderedKobo: tender === "cash" ? tendered : undefined,
        terminalReference: tender === "card_terminal" ? slip : undefined,
        customerPhone: phone,
      });
      if (r.ok) {
        router.push(`/pos/receipts/${r.number}`);
        return;
      }
      // A refused sale took nothing; a new attempt gets a new key so it is checked afresh.
      key.current = crypto.randomUUID();
      setError(r.message);
    });
  };

  return (
    <div className={styles.till}>
      <section className="stack" aria-labelledby="basket-title">
        <form onSubmit={scan} className="stack stack--sm" noValidate>
          <label htmlFor="scan" className="field__label">
            Scan or type an IMEI, serial number, SKU or barcode
          </label>
          <div className="cluster">
            <input
              id="scan"
              ref={scanRef}
              className={`input ${styles.scan}`}
              value={code}
              onChange={(e) => setCode(e.target.value)}
              autoComplete="off"
              autoFocus
              maxLength={60}
            />
            <button
              type="submit"
              className="btn btn--secondary"
              disabled={scanning || !code.trim()}
            >
              {scanning ? "Checking…" : "Add"}
            </button>
          </div>
          <p className="text-sm text-muted" role="status" aria-live="polite">
            {scanMessage}
          </p>
        </form>

        {choices.length > 0 ? (
          <div className="card stack stack--sm">
            <p className="text-sm">Which one is the customer buying?</p>
            <div className="cluster">
              {choices.map((c) => (
                <button
                  key={c.listingId}
                  type="button"
                  className="btn btn--secondary btn--sm"
                  onClick={() => add(c)}
                >
                  {condition(c.condition)} · {formatKobo(c.priceKobo)}
                </button>
              ))}
            </div>
          </div>
        ) : null}

        <h2 id="basket-title" className="text-xl">
          Basket
        </h2>
        {basket.length === 0 ? (
          <p className="text-muted">Nothing scanned yet.</p>
        ) : (
          <ul className={styles.lines}>
            {basket.map((e) => (
              <li key={e.item.listingId} className={styles.line}>
                <div className="stack stack--sm">
                  <strong>{e.item.productName}</strong>
                  <span className="text-sm text-muted">
                    {e.item.variantName} · {condition(e.item.condition)} ·{" "}
                    {e.item.sku}
                  </span>
                  <span className="text-sm text-muted">{e.item.warranty}</span>
                  {e.item.serialised ? (
                    <ul className={styles.units}>
                      {e.units.map((u) => (
                        <li key={u} className="cluster">
                          <span className="tabular-nums text-sm">{u}</span>
                          <button
                            type="button"
                            className="btn btn--ghost btn--sm"
                            aria-label={`Remove ${u}`}
                            onClick={() => removeUnit(e.item.listingId, u)}
                          >
                            Remove
                          </button>
                        </li>
                      ))}
                    </ul>
                  ) : (
                    <div className="cluster">
                      <label
                        className="text-sm"
                        htmlFor={`q-${e.item.listingId}`}
                      >
                        Quantity
                      </label>
                      <input
                        id={`q-${e.item.listingId}`}
                        className={`input ${styles.qty}`}
                        type="number"
                        inputMode="numeric"
                        min={1}
                        max={e.item.inStore}
                        value={e.quantity}
                        onChange={(ev) =>
                          setQuantity(
                            e.item.listingId,
                            Number(ev.target.value) || 1,
                          )
                        }
                      />
                      <button
                        type="button"
                        className="btn btn--ghost btn--sm"
                        onClick={() => remove(e.item.listingId)}
                      >
                        Remove
                      </button>
                    </div>
                  )}
                </div>
                <span className="tabular-nums">
                  {formatKobo(e.item.priceKobo * count(e))}
                </span>
              </li>
            ))}
          </ul>
        )}
      </section>

      <form
        onSubmit={pay}
        className={`card card--roomy stack ${styles.pay}`}
        aria-labelledby="pay-title"
        noValidate
      >
        <h2 id="pay-title" className="text-xl">
          Payment
        </h2>
        <p className={styles.total}>
          <span>Total</span>
          <span className="tabular-nums">{formatKobo(total)}</span>
        </p>
        <p className="text-sm text-muted">Prices include VAT.</p>
        <fieldset className="stack stack--sm">
          <legend className="field__label">How the customer pays</legend>
          <label className="cluster">
            <input
              type="radio"
              name="tender"
              checked={tender === "cash"}
              onChange={() => setTender("cash")}
            />
            Cash
          </label>
          <label className="cluster">
            <input
              type="radio"
              name="tender"
              checked={tender === "card_terminal"}
              onChange={() => setTender("card_terminal")}
            />
            Card on the store terminal
          </label>
        </fieldset>
        {tender === "cash" ? (
          <div className="field">
            <label htmlFor="cash" className="field__label">
              Cash handed over (₦)
            </label>
            <input
              id="cash"
              className="input"
              inputMode="decimal"
              autoComplete="off"
              value={cash}
              onChange={(e) => setCash(e.target.value)}
            />
            {change !== null && change >= 0 ? (
              <p className={styles.change} aria-live="polite">
                Change to give: {formatKobo(change)}
              </p>
            ) : null}
          </div>
        ) : (
          <div className="field">
            <label htmlFor="slip" className="field__label">
              Slip reference (RRN)
            </label>
            <p className="field__hint" id="slip-hint">
              Take the card payment on the terminal first. Only enter this once
              the slip says approved.
            </p>
            <input
              id="slip"
              className="input"
              autoComplete="off"
              aria-describedby="slip-hint"
              maxLength={40}
              value={slip}
              onChange={(e) => setSlip(e.target.value)}
            />
          </div>
        )}
        <div className="field">
          <label htmlFor="phone" className="field__label">
            Customer phone <span className="text-muted">(optional)</span>
          </label>
          <p className="field__hint" id="phone-hint">
            We text the receipt to this number.
          </p>
          <input
            id="phone"
            className="input"
            type="tel"
            inputMode="tel"
            autoComplete="off"
            aria-describedby="phone-hint"
            maxLength={20}
            value={phone}
            onChange={(e) => setPhone(e.target.value)}
          />
        </div>
        {error ? (
          <p className="alert alert--error" role="alert">
            {error}
          </p>
        ) : null}
        <button
          type="submit"
          className="btn btn--primary btn--lg btn--block"
          disabled={paying}
        >
          {paying ? "Recording…" : `Complete sale · ${formatKobo(total)}`}
        </button>
        {blocker && !error ? (
          <p className="text-sm text-muted">{blocker}</p>
        ) : null}
      </form>
    </div>
  );
}
