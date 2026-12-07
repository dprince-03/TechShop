"use client";

import { useActionState, useState } from "react";

import { ActionButton } from "@/components/ActionButton";
import { Feedback, Field } from "@/features/b2b/components/Field";
import type { StaffResult } from "@/lib/actions";

import {
  cancelOrder,
  decideOrder,
  receiveGoods,
  submitOrder,
} from "../actions";

/** Submit, approve or reject, and cancel, as the order's state allows. */
export function OrderActions({
  number,
  status,
  canManage,
  canApprove,
  nothingReceived,
}: {
  number: string;
  status: string;
  canManage: boolean;
  canApprove: boolean;
  nothingReceived: boolean;
}) {
  const [reason, setReason] = useState("");
  const noted = reason.trim().length >= 3;
  const cancellable =
    canManage &&
    nothingReceived &&
    ["draft", "awaiting_approval", "sent"].includes(status);
  if (
    !(status === "draft" && canManage) &&
    !(status === "awaiting_approval" && canApprove) &&
    !cancellable
  )
    return null;
  return (
    <div className="stack">
      <div className="field">
        <label htmlFor="po-reason" className="field__label">
          Reason{" "}
          <span className="text-muted">(required to reject or cancel)</span>
        </label>
        <input
          id="po-reason"
          className="input"
          maxLength={300}
          value={reason}
          onChange={(e) => setReason(e.target.value)}
        />
      </div>
      <div className="cluster">
        {status === "draft" && canManage ? (
          <ActionButton
            label="Submit"
            variant="inverse"
            confirm="Submit this purchase order?"
            action={() => submitOrder(number)}
          />
        ) : null}
        {status === "awaiting_approval" && canApprove ? (
          <>
            <ActionButton
              label="Approve"
              variant="inverse"
              confirm="Approve and send this purchase order to the supplier?"
              action={() => decideOrder(number, true, reason)}
            />
            <ActionButton
              label="Reject"
              variant="ghost"
              disabled={!noted}
              action={() => decideOrder(number, false, reason)}
            />
          </>
        ) : null}
        {cancellable ? (
          <ActionButton
            label="Cancel order"
            variant="ghost"
            disabled={!noted}
            confirm="Cancel this purchase order?"
            action={() => cancelOrder(number, reason)}
          />
        ) : null}
      </div>
    </div>
  );
}

export type ReceivableLine = {
  id: string;
  name: string;
  sku: string;
  serialised: boolean;
  ordered: number;
  received: number;
};

/** Book what arrived: a quantity per line; serialised lines scan one code per unit. */
export function ReceiveForm({
  number,
  lines,
}: {
  number: string;
  lines: ReceivableLine[];
}) {
  const [state, action, pending] = useActionState(
    receiveGoods.bind(null, number),
    {} as StaffResult,
  );
  return (
    <form action={action} className="stack" noValidate>
      <Feedback state={state} />
      <p className="text-sm text-muted">
        Up to 5 % over the ordered quantity is accepted. Every IMEI is checked
        against the blocked list; one blocked device stops the whole delivery.
      </p>
      {lines.map((l) => (
        <fieldset key={l.id} className="card stack stack--sm">
          <legend className="text-sm">
            <strong>{l.name}</strong>{" "}
            <span className="text-muted">{l.sku}</span> · {l.received} of{" "}
            {l.ordered} received
          </legend>
          <Field name={`qty.${l.id}`} label="Arrived now" state={state}>
            {(a) => (
              <input
                {...a}
                name={`qty.${l.id}`}
                className="input"
                inputMode="numeric"
                placeholder="0"
                style={{ maxWidth: "8rem" }}
              />
            )}
          </Field>
          {l.serialised ? (
            <Field
              name={`codes.${l.id}`}
              label="IMEIs or serial numbers"
              hint="One per line, as scanned"
              state={state}
            >
              {(a) => (
                <textarea
                  {...a}
                  name={`codes.${l.id}`}
                  className="input"
                  rows={3}
                  spellCheck={false}
                />
              )}
            </Field>
          ) : null}
        </fieldset>
      ))}
      <Field
        name="notes"
        label="Delivery note (optional)"
        hint="Supplier’s delivery note number, damage seen"
        state={state}
      >
        {(a) => <input {...a} name="notes" className="input" maxLength={500} />}
      </Field>
      <button className="btn btn--inverse" disabled={pending}>
        {pending ? "Booking…" : "Book delivery"}
      </button>
    </form>
  );
}
