"use client";

import { useState, useTransition, type ReactNode } from "react";

import type { ActionState } from "@techshop/bff";

import { confirmStepUp } from "@/features/auth/actions";

/**
 * A form's result message. When the API wants a fresh authenticator code (invites, credit,
 * transfer account), it asks for it here; the person then submits again.
 */
export function Feedback({ state }: { state: ActionState }) {
  const [code, setCode] = useState("");
  const [confirmed, setConfirmed] = useState<string | undefined>();
  const [wrong, setWrong] = useState("");
  const [pending, start] = useTransition();
  if (!state.message) return null;
  if (state.stepUp && confirmed !== state.message) {
    return (
      <div className="alert alert--warning stack stack--sm" role="alert">
        <p>
          {state.message} Use the authenticator app you set up for your TechShop
          account.
        </p>
        {wrong ? <p className="field__error">{wrong}</p> : null}
        <div className="cluster">
          <input
            className="input"
            aria-label="Authenticator code"
            inputMode="numeric"
            autoComplete="one-time-code"
            maxLength={6}
            value={code}
            onChange={(e) => setCode(e.target.value.replace(/\D/g, ""))}
            style={{ maxWidth: "9rem" }}
          />
          <button
            type="button"
            className="btn btn--inverse btn--sm"
            disabled={pending || code.length !== 6}
            onClick={() =>
              start(async () => {
                const up = await confirmStepUp(code);
                setCode("");
                if (up.ok) setConfirmed(state.message);
                else setWrong(up.message);
              })
            }
          >
            Confirm
          </button>
        </div>
      </div>
    );
  }
  if (state.stepUp) {
    return (
      <p className="alert alert--success" role="alert">
        Confirmed. Submit again to finish.
      </p>
    );
  }
  return (
    <p
      className={`alert ${state.ok ? "alert--success" : "alert--error"}`}
      role="alert"
    >
      {state.message}
    </p>
  );
}

/** A labelled control with its hint and error, linked for screen readers. */
export function Field({
  name,
  label,
  hint,
  optional,
  state,
  children,
}: {
  name: string;
  label: string;
  hint?: string;
  optional?: boolean;
  state: ActionState;
  children: (a11y: {
    id: string;
    name: string;
    "aria-invalid"?: true;
    "aria-describedby"?: string;
  }) => ReactNode;
}) {
  const id = `f-${name.replace(/\W/g, "-")}`;
  const error = state.errors?.[name];
  return (
    <div className="field">
      <label htmlFor={id} className="field__label">
        {label}{" "}
        {optional ? <span className="text-muted">(optional)</span> : null}
      </label>
      {children({
        id,
        name,
        "aria-invalid": error ? true : undefined,
        "aria-describedby": error
          ? `${id}-err`
          : hint
            ? `${id}-hint`
            : undefined,
      })}
      {hint && !error ? (
        <span id={`${id}-hint`} className="field__hint">
          {hint}
        </span>
      ) : null}
      {error ? (
        <span id={`${id}-err`} className="field__error">
          {error}
        </span>
      ) : null}
    </div>
  );
}

/** Bank details to pay into (one-time transfer). */
export function TransferDetails({
  transfer,
}: {
  transfer?: {
    bankName?: string;
    accountNumber?: string;
    amountKobo?: number;
    expiresAt?: string;
  };
}) {
  if (!transfer?.accountNumber) return null;
  return (
    <dl className="card stack stack--sm tabular-nums">
      <div className="cluster">
        <dt className="text-muted">Bank</dt>
        <dd>{transfer.bankName}</dd>
      </div>
      <div className="cluster">
        <dt className="text-muted">Account number</dt>
        <dd>
          <strong>{transfer.accountNumber}</strong>
        </dd>
      </div>
      {transfer.amountKobo ? (
        <div className="cluster">
          <dt className="text-muted">Amount</dt>
          <dd>
            {new Intl.NumberFormat("en-NG", {
              style: "currency",
              currency: "NGN",
            }).format(transfer.amountKobo / 100)}
          </dd>
        </div>
      ) : null}
      {transfer.expiresAt ? (
        <div className="cluster">
          <dt className="text-muted">Pay before</dt>
          <dd>
            {new Date(transfer.expiresAt).toLocaleString("en-NG", {
              timeZone: "Africa/Lagos",
              dateStyle: "medium",
              timeStyle: "short",
            })}
          </dd>
        </div>
      ) : null}
    </dl>
  );
}
