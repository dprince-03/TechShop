"use client";

import { useActionState, useState } from "react";

import type { ActionState } from "@techshop/bff";

import { requestQuote } from "../actions";
import { Feedback, Field } from "./Form";

type State = { code: string; name: string };
type Result = ActionState & { quoteNumber?: string };

/**
 * Quote request. Signed-in members choose which business it's for; anyone else gives their
 * organisation and contact details. Each line is what's wanted and how many.
 */
export function QuoteRequestForm({
  states,
  businesses,
}: {
  states: State[];
  businesses: { id: string; name: string }[];
}) {
  const [state, action, pending] = useActionState(requestQuote, {} as Result);
  const [rows, setRows] = useState(3);
  if (state.ok && state.quoteNumber)
    return (
      <div className="stack">
        <Feedback state={state} />
        <p className="text-sm text-muted">
          Keep the number {state.quoteNumber} for any questions.
        </p>
      </div>
    );
  return (
    <form action={action} className="stack" noValidate>
      <Feedback state={state} />
      {businesses.length ? (
        <Field name="businessId" label="For" state={state}>
          {(a) => (
            <select {...a} className="input">
              {businesses.map((b) => (
                <option key={b.id} value={b.id}>
                  {b.name}
                </option>
              ))}
            </select>
          )}
        </Field>
      ) : (
        <div className="grid" style={{ ["--grid-min" as string]: "14rem" }}>
          <Field name="companyName" label="Organisation" state={state}>
            {(a) => (
              <input
                {...a}
                className="input"
                autoComplete="organization"
                maxLength={160}
              />
            )}
          </Field>
          <Field name="contactName" label="Your name" state={state}>
            {(a) => (
              <input
                {...a}
                className="input"
                autoComplete="name"
                maxLength={120}
              />
            )}
          </Field>
          <Field name="contactPhone" label="Phone" state={state}>
            {(a) => (
              <input {...a} className="input" type="tel" autoComplete="tel" />
            )}
          </Field>
          <Field name="contactEmail" label="Email" optional state={state}>
            {(a) => (
              <input
                {...a}
                className="input"
                type="email"
                autoComplete="email"
              />
            )}
          </Field>
        </div>
      )}
      <fieldset className="stack stack--sm">
        <legend className="field__label">What you need</legend>
        {Array.from({ length: rows }, (_, i) => (
          <div key={i} className="cluster" style={{ alignItems: "flex-start" }}>
            <div style={{ flex: "1 1 18rem" }}>
              <Field
                name={`item.${i}`}
                label={`Item ${i + 1}`}
                hint={
                  i === 0
                    ? "Model and specification, e.g. HP ProBook 450 G10, 16 GB, 512 GB"
                    : undefined
                }
                state={state}
              >
                {(a) => <input {...a} className="input" maxLength={300} />}
              </Field>
            </div>
            <div style={{ flex: "0 0 7rem" }}>
              <Field name={`qty.${i}`} label="Quantity" state={state}>
                {(a) => (
                  <input
                    {...a}
                    className="input"
                    inputMode="numeric"
                    placeholder="1"
                  />
                )}
              </Field>
            </div>
          </div>
        ))}
        {rows < 20 ? (
          <div>
            <button
              type="button"
              className="btn btn--ghost btn--sm"
              onClick={() => setRows((n) => n + 1)}
            >
              Add another item
            </button>
          </div>
        ) : null}
      </fieldset>
      <div className="grid" style={{ ["--grid-min" as string]: "14rem" }}>
        <Field name="deliveryState" label="Deliver to" optional state={state}>
          {(a) => (
            <select {...a} className="input" defaultValue="">
              <option value="">Not sure yet</option>
              {states.map((s) => (
                <option key={s.code} value={s.code}>
                  {s.name}
                </option>
              ))}
            </select>
          )}
        </Field>
        <Field name="neededBy" label="Needed by" optional state={state}>
          {(a) => <input {...a} className="input" type="date" />}
        </Field>
      </div>
      <label className="cluster">
        <input type="checkbox" name="needsVatInvoice" defaultChecked />{" "}
        <span>We need a VAT invoice</span>
      </label>
      <label className="cluster">
        <input type="checkbox" name="wantsCredit" />{" "}
        <span>We’d like to pay on credit terms</span>
      </label>
      <Field name="notes" label="Anything else" optional state={state}>
        {(a) => <textarea {...a} className="input" rows={3} maxLength={1000} />}
      </Field>
      {/* Left empty by people; bots fill it in. */}
      <div className="visually-hidden" aria-hidden="true">
        <label>
          Website
          <input name="website" tabIndex={-1} autoComplete="off" />
        </label>
      </div>
      <div>
        <button className="btn btn--primary" disabled={pending}>
          {pending ? "Sending…" : "Request a quote"}
        </button>
      </div>
    </form>
  );
}
