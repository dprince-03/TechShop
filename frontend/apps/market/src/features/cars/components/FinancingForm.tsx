"use client";

import { useActionState } from "react";

import { askFinancing, type CarFormState } from "../actions";
import { incomeOptions } from "../labels";

import styles from "./ViewingForm.module.css";

/**
 * Financing enquiry. TechShop doesn't lend: the car team calls back, and passes details to a
 * finance partner only when the customer ticks consent (NDPA).
 */
export function FinancingForm({ slug }: { slug: string }) {
  const [state, action, pending] = useActionState<CarFormState, FormData>(
    askFinancing.bind(null, slug),
    {},
  );
  const err = state.errors ?? {};

  if (state.ok && state.done) {
    return (
      <div className={styles.done} role="status">
        <p className={styles.doneTitle}>Enquiry sent</p>
        <p className="text-sm">{state.done}</p>
      </div>
    );
  }

  const field = (
    name: string,
    labelText: string,
    props: React.InputHTMLAttributes<HTMLInputElement>,
    optional = false,
  ) => (
    <div className={styles.field}>
      <label htmlFor={`f-${name}`}>
        {labelText}
        {optional ? <span className={styles.optional}> (optional)</span> : null}
      </label>
      <input
        id={`f-${name}`}
        name={name}
        aria-invalid={!!err[name]}
        aria-describedby={err[name] ? `f-${name}-err` : undefined}
        {...props}
      />
      {err[name] ? (
        <p id={`f-${name}-err`} className={styles.error}>
          {err[name]}
        </p>
      ) : null}
    </div>
  );

  return (
    <form
      action={action}
      className={styles.form}
      noValidate
      aria-labelledby="financing-title"
    >
      <h2 id="financing-title" className={styles.title}>
        Ask about financing
      </h2>
      {state.message ? (
        <p className="alert alert--error" role="alert">
          {state.message}
        </p>
      ) : null}
      {field("name", "Full name", { autoComplete: "name", required: true })}
      {field("phone", "Phone number", {
        type: "tel",
        inputMode: "tel",
        autoComplete: "tel",
        placeholder: "0803 123 4567",
        required: true,
      })}
      {field("email", "Email", { type: "email", autoComplete: "email" }, true)}
      <div className={styles.field}>
        <label htmlFor="f-income">
          Monthly income <span className={styles.optional}>(optional)</span>
        </label>
        <select id="f-income" name="incomeBand" defaultValue="">
          <option value="">Prefer not to say</option>
          {incomeOptions.map((o) => (
            <option key={o.value} value={o.value}>
              {o.label}
            </option>
          ))}
        </select>
      </div>
      {field(
        "downPayment",
        "Down payment you can make (₦)",
        { inputMode: "numeric", autoComplete: "off", placeholder: "2,000,000" },
        true,
      )}
      <label className={styles.check}>
        <input type="checkbox" name="shareConsent" />
        <span>
          TechShop may share my name, phone and these answers with a finance
          partner so they can make me an offer.
        </span>
      </label>
      <div className={styles.trap} aria-hidden="true">
        <label htmlFor="f-website">Website</label>
        <input id="f-website" name="website" tabIndex={-1} autoComplete="off" />
      </div>
      <button
        type="submit"
        className="btn btn--secondary btn--block"
        disabled={pending}
      >
        {pending ? "Sending…" : "Send enquiry"}
      </button>
    </form>
  );
}
