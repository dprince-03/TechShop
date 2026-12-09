"use client";

import { useActionState } from "react";

import { requestViewing, type CarFormState } from "../actions";
import { slotOptions } from "../labels";

import styles from "./ViewingForm.module.css";

/** Lagos calendar day as YYYY-MM-DD (the API counts the 30-day window in Lagos time). */
const lagosDay = (offsetDays = 0) =>
  new Date(Date.now() + offsetDays * 86_400_000).toLocaleDateString("en-CA", {
    timeZone: "Africa/Lagos",
  });

function FieldError({ id, msg }: { id: string; msg?: string }) {
  return msg ? (
    <p id={id} className={styles.error}>
      {msg}
    </p>
  ) : null;
}

/** Viewing request: sent to the dealer through the API; the customer gets an SMS. */
export function ViewingForm({
  slug,
  carTitle,
}: {
  slug: string;
  carTitle: string;
}) {
  const [state, action, pending] = useActionState<CarFormState, FormData>(
    requestViewing.bind(null, slug),
    {},
  );
  const err = state.errors ?? {};

  if (state.ok && state.done) {
    return (
      <div className={styles.done} role="status">
        <p className={styles.doneTitle}>Viewing requested</p>
        <p className="text-sm">
          {carTitle}: reference <strong>{state.reference}</strong>.
        </p>
        <p className="text-sm">{state.done}</p>
      </div>
    );
  }

  return (
    <form
      action={action}
      className={styles.form}
      noValidate
      aria-labelledby="viewing-title"
    >
      <h2 id="viewing-title" className={styles.title}>
        Book a viewing
      </h2>
      {state.message ? (
        <p className="alert alert--error" role="alert">
          {state.message}
        </p>
      ) : null}

      <div className={styles.field}>
        <label htmlFor="v-name">Full name</label>
        <input
          id="v-name"
          name="name"
          autoComplete="name"
          required
          aria-invalid={!!err.name}
          aria-describedby={err.name ? "v-name-err" : undefined}
        />
        <FieldError id="v-name-err" msg={err.name} />
      </div>

      <div className={styles.field}>
        <label htmlFor="v-phone">Phone number</label>
        <input
          id="v-phone"
          name="phone"
          type="tel"
          inputMode="tel"
          autoComplete="tel"
          placeholder="0803 123 4567"
          required
          aria-invalid={!!err.phone}
          aria-describedby={err.phone ? "v-phone-err" : "v-phone-hint"}
        />
        {err.phone ? (
          <FieldError id="v-phone-err" msg={err.phone} />
        ) : (
          <p id="v-phone-hint" className={styles.hint}>
            The dealer will call to confirm the time.
          </p>
        )}
      </div>

      <div className={styles.row}>
        <div className={styles.field}>
          <label htmlFor="v-date">Day</label>
          <input
            id="v-date"
            name="date"
            type="date"
            min={lagosDay()}
            max={lagosDay(30)}
            required
            aria-invalid={!!err.date}
            aria-describedby={err.date ? "v-date-err" : undefined}
          />
          <FieldError id="v-date-err" msg={err.date} />
        </div>
        <div className={styles.field}>
          <label htmlFor="v-slot">Time</label>
          <select id="v-slot" name="slot" defaultValue="morning">
            {slotOptions.map((s) => (
              <option key={s.value} value={s.value}>
                {s.label}
              </option>
            ))}
          </select>
        </div>
      </div>

      <div className={styles.field}>
        <label htmlFor="v-note">
          Questions for the dealer{" "}
          <span className={styles.optional}>(optional)</span>
        </label>
        <textarea id="v-note" name="notes" rows={3} maxLength={500} />
      </div>

      {/* Spam trap: people don't see or fill this. */}
      <div className={styles.trap} aria-hidden="true">
        <label htmlFor="v-website">Website</label>
        <input id="v-website" name="website" tabIndex={-1} autoComplete="off" />
      </div>

      <button
        type="submit"
        className="btn btn--primary btn--lg btn--block"
        disabled={pending}
      >
        {pending ? "Sending…" : "Request viewing"}
      </button>
      <p className={styles.hint}>
        Free to book. You pay the dealer only after you’ve seen the car.
      </p>
    </form>
  );
}
