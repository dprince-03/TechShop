"use client";

import type { ActionState } from "@techshop/bff";

import { Field } from "./Form";

// Delivery address and payment method: the same fields whether a business accepts a quote or
// checks out its cart.

type State = { code: string; name: string };

export type Address = {
  id: string;
  recipientName: string;
  line1: string;
  city: string;
  stateCode: string;
};

export const StateSelect = ({
  states,
  a,
  value,
}: {
  states: State[];
  a: Record<string, unknown>;
  value?: string;
}) => (
  <select {...a} className="input" defaultValue={value ?? ""}>
    <option value="" disabled>
      Choose a state
    </option>
    {states.map((s) => (
      <option key={s.code} value={s.code}>
        {s.name}
      </option>
    ))}
  </select>
);

/** Saved addresses (or a new one) and how to pay; "On account" only when credit covers it. */
export function OrderFields({
  addresses,
  states,
  state,
  creditAvailable,
  addressId,
  onAddress,
}: {
  addresses: Address[];
  states: State[];
  state: ActionState;
  creditAvailable: boolean;
  addressId: string;
  onAddress: (id: string) => void;
}) {
  return (
    <>
      <fieldset className="stack stack--sm">
        <legend className="field__label">Deliver to</legend>
        {addresses.map((a) => (
          <label key={a.id} className="cluster">
            <input
              type="radio"
              name="addressId"
              value={a.id}
              checked={addressId === a.id}
              onChange={() => onAddress(a.id)}
            />
            <span>
              {a.recipientName}, {a.line1}, {a.city} ({a.stateCode})
            </span>
          </label>
        ))}
        <label className="cluster">
          <input
            type="radio"
            name="addressId"
            value="new"
            checked={addressId === "new"}
            onChange={() => onAddress("new")}
          />
          <span>A new address</span>
        </label>
      </fieldset>
      {addressId === "new" ? (
        <div className="grid" style={{ ["--grid-min" as string]: "14rem" }}>
          <Field name="recipientName" label="Received by" state={state}>
            {(a) => <input {...a} className="input" maxLength={120} />}
          </Field>
          <Field name="phone" label="Their phone" state={state}>
            {(a) => <input {...a} className="input" type="tel" />}
          </Field>
          <Field name="line1" label="Street address" state={state}>
            {(a) => <input {...a} className="input" maxLength={200} />}
          </Field>
          <Field name="city" label="City" state={state}>
            {(a) => <input {...a} className="input" maxLength={80} />}
          </Field>
          <Field name="stateCode" label="State" state={state}>
            {(a) => <StateSelect states={states} a={a} />}
          </Field>
        </div>
      ) : null}
      <fieldset className="stack stack--sm">
        <legend className="field__label">Pay by</legend>
        {creditAvailable ? (
          <label className="cluster">
            <input type="radio" name="provider" value="credit" defaultChecked />
            <span>On account (pay the invoice within your credit term)</span>
          </label>
        ) : null}
        <label className="cluster">
          <input
            type="radio"
            name="provider"
            value="paystack"
            defaultChecked={!creditAvailable}
          />
          <span>Card</span>
        </label>
        <label className="cluster">
          <input type="radio" name="provider" value="moniepoint" />
          <span>Bank transfer</span>
        </label>
      </fieldset>
    </>
  );
}
