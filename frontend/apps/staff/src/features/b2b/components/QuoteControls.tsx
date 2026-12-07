"use client";

import { useActionState, useState } from "react";

import { ActionButton } from "@/components/ActionButton";
import type { StaffResult } from "@/lib/actions";

import { claimQuote, closeQuote, priceQuote, sendQuote } from "../actions";
import { Feedback, Field } from "./Field";

export type PricingLine = {
  listingId?: string;
  description?: string;
  name: string;
  sku?: string;
  quantity: number;
  available?: number;
  listPriceKobo?: number;
  unitPriceKobo?: number;
  quotable: boolean;
};

const naira = (kobo?: number) => (kobo ? String(kobo / 100) : "");

/** Price each requested line (list price and stock shown), the delivery fee and validity. */
export function PricingForm({
  number,
  lines,
  deliveryFeeKobo,
  validUntil,
  staffNote,
  minDate,
}: {
  number: string;
  lines: PricingLine[];
  deliveryFeeKobo?: number;
  validUntil?: string;
  staffNote?: string;
  minDate: string;
}) {
  const [state, action, pending] = useActionState(
    priceQuote.bind(null, number),
    {} as StaffResult,
  );
  return (
    <form action={action} className="stack" noValidate>
      <Feedback state={state} />
      <input type="hidden" name="lineCount" value={lines.length} />
      <ol className="stack" style={{ listStyle: "none", padding: 0 }}>
        {lines.map((l, i) => (
          <li key={i} className="card stack stack--sm">
            <p>
              <strong>{l.name}</strong>{" "}
              {l.sku ? (
                <span className="text-muted text-sm">{l.sku}</span>
              ) : null}
            </p>
            {l.quotable && l.listingId ? (
              <>
                <input
                  type="hidden"
                  name={`line.${i}.listingId`}
                  value={l.listingId}
                />
                <input
                  type="hidden"
                  name={`line.${i}.description`}
                  value={l.description ?? ""}
                />
                <p className="text-sm text-muted tabular-nums">
                  List price{" "}
                  {l.listPriceKobo
                    ? `₦${(l.listPriceKobo / 100).toLocaleString("en-NG")}`
                    : "not set"}{" "}
                  · {l.available ?? 0} available
                </p>
                <div
                  className="grid"
                  style={{ ["--grid-min" as string]: "10rem" }}
                >
                  <Field
                    name={`line.${i}.quantity`}
                    label="Quantity"
                    state={state}
                  >
                    {(a) => (
                      <input
                        {...a}
                        name={`line.${i}.quantity`}
                        className="input"
                        inputMode="numeric"
                        defaultValue={l.quantity}
                      />
                    )}
                  </Field>
                  <Field
                    name={`line.${i}.price`}
                    label="Unit price (₦, VAT incl.)"
                    state={state}
                  >
                    {(a) => (
                      <input
                        {...a}
                        name={`line.${i}.price`}
                        className="input"
                        inputMode="decimal"
                        defaultValue={naira(l.unitPriceKobo ?? l.listPriceKobo)}
                      />
                    )}
                  </Field>
                </div>
              </>
            ) : (
              <p className="text-sm text-muted">
                Not a TechShop listing
                {l.description ? `: “${l.description}”` : ""}. Leave it out, or
                close the request if nothing can be offered.
              </p>
            )}
          </li>
        ))}
      </ol>
      <div className="grid" style={{ ["--grid-min" as string]: "12rem" }}>
        <Field
          name="deliveryFee"
          label="Delivery fee (₦)"
          hint="0 for free delivery"
          state={state}
        >
          {(a) => (
            <input
              {...a}
              name="deliveryFee"
              className="input"
              inputMode="decimal"
              defaultValue={naira(deliveryFeeKobo) || "0"}
            />
          )}
        </Field>
        <Field name="validUntil" label="Valid until" state={state}>
          {(a) => (
            <input
              {...a}
              name="validUntil"
              type="date"
              className="input"
              min={minDate}
              defaultValue={validUntil?.slice(0, 10)}
            />
          )}
        </Field>
      </div>
      <Field
        name="staffNote"
        label="Note to the customer (optional)"
        state={state}
      >
        {(a) => (
          <textarea
            {...a}
            name="staffNote"
            className="input"
            rows={2}
            maxLength={500}
            defaultValue={staffNote}
          />
        )}
      </Field>
      <button className="btn btn--secondary" disabled={pending}>
        {pending ? "Saving…" : "Save pricing"}
      </button>
    </form>
  );
}

/** Take, send or close a quote. */
export function QuoteActions({
  number,
  status,
  assigned,
  priced,
}: {
  number: string;
  status: string;
  assigned: boolean;
  priced: boolean;
}) {
  const [reason, setReason] = useState("");
  const open = status === "requested" || status === "drafting";
  if (!open) return null;
  return (
    <div className="stack">
      <div className="cluster">
        {!assigned ? (
          <ActionButton
            label="Take this quote"
            action={() => claimQuote(number)}
          />
        ) : null}
        {priced ? (
          <ActionButton
            label="Send to customer"
            variant="inverse"
            confirm="Send this quote? The customer can accept it at these prices."
            action={() => sendQuote(number)}
          />
        ) : null}
      </div>
      <div className="cluster">
        <input
          className="input"
          aria-label="Reason for closing"
          placeholder="Reason to close (sent to the customer)"
          value={reason}
          maxLength={300}
          onChange={(e) => setReason(e.target.value)}
          style={{ maxWidth: "22rem" }}
        />
        <ActionButton
          label="Close request"
          variant="ghost"
          disabled={reason.trim().length < 3}
          action={() => closeQuote(number, reason)}
        />
      </div>
    </div>
  );
}
