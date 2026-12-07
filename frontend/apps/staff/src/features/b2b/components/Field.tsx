"use client";

import { useState, useTransition, type ReactNode } from "react";

import { confirmStepUp } from "@/features/auth/actions";
import type { StaffResult } from "@/lib/actions";

/**
 * Form message shown above the fields after a submit. When the API asks for a fresh
 * authenticator check, it asks for the code here (inside the form, so no nested form); the
 * person then submits again.
 */
export function Feedback({ state }: { state: StaffResult }) {
  const [code, setCode] = useState("");
  const [confirmed, setConfirmed] = useState<string | null>(null);
  const [wrong, setWrong] = useState("");
  const [pending, start] = useTransition();
  if (!state.message) return null;
  if (state.stepUp && confirmed !== state.message) {
    return (
      <div className="alert alert--warning stack stack--sm" role="alert">
        <p>{state.message}</p>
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

/** A labelled control with its error, linked for screen readers. */
export function Field({
  name,
  label,
  hint,
  state,
  children,
}: {
  name: string;
  label: string;
  hint?: string;
  state: StaffResult;
  children: (a11y: {
    id: string;
    "aria-invalid"?: true;
    "aria-describedby"?: string;
  }) => ReactNode;
}) {
  const id = `f-${name.replace(/\W/g, "-")}`;
  const error = state.errors?.[name];
  return (
    <div className="field">
      <label htmlFor={id} className="field__label">
        {label}
      </label>
      {children({
        id,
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
