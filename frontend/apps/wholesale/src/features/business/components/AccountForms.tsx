"use client";

import { useActionState, useState, useTransition } from "react";

import type { ActionState } from "@techshop/bff";

import {
  acceptQuote,
  applyForCredit,
  decideApproval,
  declineQuote,
  openTransferAccount,
  payInvoice,
  registerBusiness,
  type PayState,
} from "../actions";
import { Feedback, Field, TransferDetails } from "./Form";

type State = { code: string; name: string };

const TYPES: [string, string][] = [
  ["office_sme", "Office or SME"],
  ["school", "School"],
  ["reseller", "Reseller"],
  ["government", "Government agency"],
  ["ngo", "NGO"],
  ["healthcare", "Healthcare"],
  ["other", "Other"],
];

const StateSelect = ({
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

export function RegisterForm({ states }: { states: State[] }) {
  const [state, action, pending] = useActionState(
    registerBusiness,
    {} as ActionState,
  );
  return (
    <form action={action} className="stack" noValidate>
      <Feedback state={state} />
      <div className="grid" style={{ ["--grid-min" as string]: "15rem" }}>
        <Field
          name="legalName"
          label="Registered name"
          hint="As on your CAC certificate"
          state={state}
        >
          {(a) => (
            <input
              {...a}
              className="input"
              autoComplete="organization"
              required
              maxLength={160}
            />
          )}
        </Field>
        <Field name="type" label="Kind of organisation" state={state}>
          {(a) => (
            <select {...a} className="input" defaultValue="">
              <option value="" disabled>
                Choose one
              </option>
              {TYPES.map(([v, l]) => (
                <option key={v} value={v}>
                  {l}
                </option>
              ))}
            </select>
          )}
        </Field>
        <Field
          name="rcNumber"
          label="CAC number"
          hint="RC, BN or IT number, for example RC1234567"
          state={state}
        >
          {(a) => (
            <input
              {...a}
              className="input"
              autoComplete="off"
              required
              maxLength={20}
            />
          )}
        </Field>
        <Field
          name="tin"
          label="Tax ID (TIN)"
          optional
          hint="Printed on your VAT invoices"
          state={state}
        >
          {(a) => <input {...a} className="input" maxLength={14} />}
        </Field>
        <Field name="sizeBand" label="Number of staff" optional state={state}>
          {(a) => (
            <select {...a} className="input" defaultValue="">
              <option value="">Prefer not to say</option>
              {["1-10", "11-50", "51-200", "201-1000", "1000+"].map((s) => (
                <option key={s} value={s}>
                  {s}
                </option>
              ))}
            </select>
          )}
        </Field>
        <Field name="phone" label="Business phone" state={state}>
          {(a) => (
            <input
              {...a}
              className="input"
              type="tel"
              autoComplete="tel"
              required
            />
          )}
        </Field>
        <Field
          name="email"
          label="Accounts email"
          hint="Invoices and reminders are sent here"
          state={state}
        >
          {(a) => (
            <input
              {...a}
              className="input"
              type="email"
              autoComplete="email"
              required
            />
          )}
        </Field>
      </div>
      <Field name="addressLine" label="Street address" state={state}>
        {(a) => (
          <input
            {...a}
            className="input"
            autoComplete="street-address"
            required
            maxLength={200}
          />
        )}
      </Field>
      <div className="grid" style={{ ["--grid-min" as string]: "15rem" }}>
        <Field name="city" label="City or town" state={state}>
          {(a) => (
            <input
              {...a}
              className="input"
              autoComplete="address-level2"
              required
              maxLength={80}
            />
          )}
        </Field>
        <Field name="stateCode" label="State" state={state}>
          {(a) => <StateSelect states={states} a={a} />}
        </Field>
      </div>
      <p className="text-sm text-muted">
        You become the account’s admin. Our team checks the details before trade
        prices and credit are switched on.
      </p>
      <div>
        <button className="btn btn--primary" disabled={pending}>
          {pending ? "Registering…" : "Register business"}
        </button>
      </div>
    </form>
  );
}

type Address = {
  id: string;
  recipientName: string;
  line1: string;
  city: string;
  stateCode: string;
};

/** Accept a sent quote: where to deliver, how to pay (on account when credit is approved). */
export function AcceptQuoteForm({
  businessId,
  number,
  addresses,
  states,
  creditAvailable,
  idempotencyKey,
}: {
  businessId: string;
  number: string;
  addresses: Address[];
  states: State[];
  creditAvailable: boolean;
  idempotencyKey: string;
}) {
  const [state, action, pending] = useActionState(
    acceptQuote.bind(null, businessId, number),
    {} as PayState,
  );
  const [addressId, setAddressId] = useState(addresses[0]?.id ?? "new");
  if (state.ok)
    return (
      <div className="stack">
        <Feedback state={state} />
        <TransferDetails transfer={state.transfer} />
      </div>
    );
  return (
    <form action={action} className="stack" noValidate>
      <Feedback state={state} />
      <input type="hidden" name="key" value={idempotencyKey} />
      <fieldset className="stack stack--sm">
        <legend className="field__label">Deliver to</legend>
        {addresses.map((a) => (
          <label key={a.id} className="cluster">
            <input
              type="radio"
              name="addressId"
              value={a.id}
              checked={addressId === a.id}
              onChange={() => setAddressId(a.id)}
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
            onChange={() => setAddressId("new")}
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
      <div>
        <button className="btn btn--primary" disabled={pending}>
          {pending ? "Placing order…" : "Accept and place order"}
        </button>
      </div>
    </form>
  );
}

export function DeclineQuote({
  businessId,
  number,
}: {
  businessId: string;
  number: string;
}) {
  const [reason, setReason] = useState("");
  const [result, setResult] = useState<ActionState>({});
  const [pending, start] = useTransition();
  return (
    <div className="stack stack--sm">
      <Feedback state={result} />
      <div className="cluster">
        <input
          className="input"
          aria-label="Why you’re declining (optional)"
          placeholder="Why (optional)"
          value={reason}
          maxLength={300}
          onChange={(e) => setReason(e.target.value)}
          style={{ maxWidth: "20rem" }}
        />
        <button
          type="button"
          className="btn btn--ghost btn--sm"
          disabled={pending}
          onClick={() => {
            if (window.confirm("Decline this quote?"))
              start(async () =>
                setResult(await declineQuote(businessId, number, reason)),
              );
          }}
        >
          Decline quote
        </button>
      </div>
    </div>
  );
}

export function PayInvoiceForm({
  businessId,
  number,
  balanceNaira,
  idempotencyKey,
}: {
  businessId: string;
  number: string;
  balanceNaira: number;
  idempotencyKey: string;
}) {
  const [state, action, pending] = useActionState(
    payInvoice.bind(null, businessId, number),
    {} as PayState,
  );
  return (
    <form action={action} className="stack" noValidate>
      <Feedback state={state} />
      <TransferDetails transfer={state.transfer} />
      <input type="hidden" name="key" value={idempotencyKey} />
      <div className="grid" style={{ ["--grid-min" as string]: "13rem" }}>
        <Field
          name="amount"
          label="Amount (₦)"
          hint="Pay all or part"
          state={state}
        >
          {(a) => (
            <input
              {...a}
              className="input"
              inputMode="decimal"
              defaultValue={balanceNaira.toFixed(2)}
            />
          )}
        </Field>
        <Field name="provider" label="Pay by" state={state}>
          {(a) => (
            <select {...a} className="input" defaultValue="paystack">
              <option value="paystack">Card</option>
              <option value="moniepoint">
                Bank transfer (one-time account)
              </option>
            </select>
          )}
        </Field>
      </div>
      <div>
        <button className="btn btn--primary" disabled={pending}>
          {pending ? "Starting payment…" : "Pay"}
        </button>
      </div>
    </form>
  );
}

export function CreditForm({ businessId }: { businessId: string }) {
  const [state, action, pending] = useActionState(
    applyForCredit.bind(null, businessId),
    {} as ActionState,
  );
  return (
    <form action={action} className="stack" noValidate>
      <Feedback state={state} />
      <div className="grid" style={{ ["--grid-min" as string]: "13rem" }}>
        <Field name="limit" label="Limit you need (₦)" state={state}>
          {(a) => (
            <input {...a} className="input" inputMode="decimal" required />
          )}
        </Field>
        <Field name="termDays" label="Pay within" state={state}>
          {(a) => (
            <select {...a} className="input" defaultValue="30">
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
        label="Anything we should know"
        optional
        hint="Typical monthly spend, references, who to call"
        state={state}
      >
        {(a) => <textarea {...a} className="input" rows={3} maxLength={500} />}
      </Field>
      <div>
        <button className="btn btn--inverse" disabled={pending}>
          {pending ? "Sending…" : "Apply for credit"}
        </button>
      </div>
    </form>
  );
}

export function TransferAccountForm({ businessId }: { businessId: string }) {
  const [state, action, pending] = useActionState(
    openTransferAccount.bind(null, businessId),
    {} as ActionState,
  );
  return (
    <form action={action} className="stack" noValidate>
      <Feedback state={state} />
      <p className="text-sm text-muted">
        The bank needs a director’s BVN or NIN to open the account. We pass it
        to the bank and don’t keep it.
      </p>
      <div className="grid" style={{ ["--grid-min" as string]: "13rem" }}>
        <Field name="idType" label="Number type" state={state}>
          {(a) => (
            <select {...a} className="input" defaultValue="bvn">
              <option value="bvn">BVN</option>
              <option value="nin">NIN</option>
            </select>
          )}
        </Field>
        <Field name="idNumber" label="11-digit number" state={state}>
          {(a) => (
            <input
              {...a}
              className="input"
              inputMode="numeric"
              autoComplete="off"
              maxLength={11}
            />
          )}
        </Field>
      </div>
      <div>
        <button className="btn btn--inverse" disabled={pending}>
          {pending ? "Opening…" : "Open transfer account"}
        </button>
      </div>
    </form>
  );
}

export function ApprovalActions({
  businessId,
  orderId,
}: {
  businessId: string;
  orderId: string;
}) {
  const [reason, setReason] = useState("");
  const [result, setResult] = useState<PayState>({});
  const [pending, start] = useTransition();
  return (
    <div className="stack stack--sm">
      <Feedback state={result} />
      <TransferDetails transfer={result.transfer} />
      {result.ok ? null : (
        <div className="cluster">
          <button
            type="button"
            className="btn btn--inverse btn--sm"
            disabled={pending}
            onClick={() =>
              start(async () =>
                setResult(
                  await decideApproval(businessId, orderId, true, reason),
                ),
              )
            }
          >
            Approve
          </button>
          <input
            className="input"
            aria-label="Reason to reject"
            placeholder="Reason to reject"
            value={reason}
            maxLength={300}
            onChange={(e) => setReason(e.target.value)}
            style={{ maxWidth: "16rem" }}
          />
          <button
            type="button"
            className="btn btn--ghost btn--sm"
            disabled={pending || reason.trim().length < 3}
            onClick={() =>
              start(async () =>
                setResult(
                  await decideApproval(businessId, orderId, false, reason),
                ),
              )
            }
          >
            Reject
          </button>
        </div>
      )}
    </div>
  );
}
