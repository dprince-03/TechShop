"use client";

import { useActionState } from "react";

import type { StaffResult } from "@/lib/actions";

import { recordPayment } from "../actions";
import { Feedback, Field } from "./Field";

/** A cheque or bank transfer finance has seen clear in the bank. */
export function RecordPaymentForm({
  id,
  today,
}: {
  id: string;
  today: string;
}) {
  const [state, action, pending] = useActionState(
    recordPayment.bind(null, id),
    {} as StaffResult,
  );
  return (
    <form action={action} className="stack" noValidate>
      <Feedback state={state} />
      <p className="text-sm text-muted">
        Record it only once the money has cleared. Each reference can be
        recorded once.
      </p>
      <div className="grid" style={{ ["--grid-min" as string]: "12rem" }}>
        <Field name="method" label="Method" state={state}>
          {(a) => (
            <select {...a} name="method" className="input">
              <option value="bank_transfer">Bank transfer</option>
              <option value="cheque">Cheque</option>
            </select>
          )}
        </Field>
        <Field
          name="reference"
          label="Reference or cheque number"
          state={state}
        >
          {(a) => (
            <input
              {...a}
              name="reference"
              className="input"
              maxLength={60}
              required
            />
          )}
        </Field>
        <Field name="amount" label="Amount (₦)" state={state}>
          {(a) => (
            <input
              {...a}
              name="amount"
              className="input"
              inputMode="decimal"
              required
            />
          )}
        </Field>
        <Field name="receivedOn" label="Cleared on" state={state}>
          {(a) => (
            <input
              {...a}
              name="receivedOn"
              className="input"
              type="date"
              max={today}
              defaultValue={today}
              required
            />
          )}
        </Field>
        <Field
          name="invoiceNumber"
          label="Invoice (optional)"
          hint="Otherwise oldest first"
          state={state}
        >
          {(a) => (
            <input
              {...a}
              name="invoiceNumber"
              className="input"
              placeholder="INV-…"
              maxLength={30}
            />
          )}
        </Field>
      </div>
      <Field name="note" label="Note (optional)" state={state}>
        {(a) => <input {...a} name="note" className="input" maxLength={300} />}
      </Field>
      <button className="btn btn--inverse" disabled={pending}>
        {pending ? "Recording…" : "Record payment"}
      </button>
    </form>
  );
}
