"use client";

import { useActionState, useState } from "react";

import { ActionButton } from "@/components/ActionButton";
import type { StaffResult } from "@/lib/actions";

import { decideCredit, proposeCredit, setCreditStatus } from "../actions";
import { Feedback, Field } from "./Field";

/** Step 1: propose a limit and term. */
export function ProposeCreditForm({
  id,
  requestedNaira,
}: {
  id: string;
  requestedNaira?: number;
}) {
  const [state, action, pending] = useActionState(
    proposeCredit.bind(null, id),
    {} as StaffResult,
  );
  return (
    <form action={action} className="stack" noValidate>
      <Feedback state={state} />
      <div className="grid" style={{ ["--grid-min" as string]: "12rem" }}>
        <Field name="limit" label="Limit (₦)" state={state}>
          {(a) => (
            <input
              {...a}
              name="limit"
              className="input"
              inputMode="decimal"
              defaultValue={requestedNaira || undefined}
              required
            />
          )}
        </Field>
        <Field name="termDays" label="Pay within" state={state}>
          {(a) => (
            <select {...a} name="termDays" className="input" defaultValue="30">
              {[7, 14, 30, 60, 90].map((d) => (
                <option key={d} value={d}>
                  {d} days
                </option>
              ))}
            </select>
          )}
        </Field>
      </div>
      <Field
        name="note"
        label="Why this limit"
        hint="Trading history, references, documents seen. The approver reads it."
        state={state}
      >
        {(a) => (
          <textarea
            {...a}
            name="note"
            className="input"
            rows={3}
            maxLength={300}
            required
          />
        )}
      </Field>
      <button className="btn btn--inverse" disabled={pending}>
        {pending ? "Saving…" : "Propose"}
      </button>
    </form>
  );
}

/** Step 2: approve or decline (the API refuses the person who proposed it). */
export function CreditDecision({ id }: { id: string }) {
  const [note, setNote] = useState("");
  return (
    <div className="stack">
      <div className="field">
        <label htmlFor="credit-note" className="field__label">
          Note <span className="text-muted">(required to decline)</span>
        </label>
        <input
          id="credit-note"
          className="input"
          maxLength={300}
          value={note}
          onChange={(e) => setNote(e.target.value)}
        />
      </div>
      <div className="cluster">
        <ActionButton
          label="Approve credit"
          variant="inverse"
          confirm="Approve this credit line?"
          action={() => decideCredit(id, true, note)}
        />
        <ActionButton
          label="Decline"
          variant="ghost"
          disabled={note.trim().length < 3}
          action={() => decideCredit(id, false, note)}
        />
      </div>
    </div>
  );
}

/** Hold, suspend, close or reinstate an approved line. */
export function CreditStatusControls({
  id,
  status,
}: {
  id: string;
  status: string;
}) {
  const [reason, setReason] = useState("");
  const noted = reason.trim().length >= 3;
  return (
    <div className="stack">
      <div className="field">
        <label htmlFor="credit-reason" className="field__label">
          Reason
        </label>
        <input
          id="credit-reason"
          className="input"
          maxLength={300}
          value={reason}
          onChange={(e) => setReason(e.target.value)}
        />
      </div>
      <div className="cluster">
        {status === "approved" ? (
          <>
            <ActionButton
              label="Put on hold"
              disabled={!noted}
              action={() => setCreditStatus(id, "on_hold", reason)}
            />
            <ActionButton
              label="Suspend"
              variant="ghost"
              disabled={!noted}
              action={() => setCreditStatus(id, "suspended", reason)}
            />
          </>
        ) : null}
        {status === "on_hold" || status === "suspended" ? (
          <ActionButton
            label="Reinstate"
            variant="inverse"
            disabled={!noted}
            action={() => setCreditStatus(id, "approved", reason)}
          />
        ) : null}
        {["approved", "on_hold", "suspended"].includes(status) ? (
          <ActionButton
            label="Close"
            variant="ghost"
            disabled={!noted}
            confirm="Close this credit line? Open invoices stay owed."
            action={() => setCreditStatus(id, "closed", reason)}
          />
        ) : null}
      </div>
    </div>
  );
}
