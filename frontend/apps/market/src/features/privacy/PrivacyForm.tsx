"use client";

import { useState, useTransition } from "react";

import { saveChoices } from "./actions";
import styles from "./Privacy.module.css";
import type { Choices } from "./server";

/** Both purposes, each with what it does; personalisation needs analytics. */
export function PrivacyForm({ initial }: { initial: Choices | null }) {
  const [analytics, setAnalytics] = useState(initial?.analytics ?? false);
  const [personal, setPersonal] = useState(initial?.personalisation ?? false);
  const [status, setStatus] = useState<{ ok: boolean; text: string } | null>(
    null,
  );
  const [pending, start] = useTransition();

  const submit = (e: React.FormEvent) => {
    e.preventDefault();
    start(async () => {
      const r = await saveChoices({ analytics, personalisation: personal });
      setStatus(
        r.ok
          ? { ok: true, text: "Saved. Your choices apply from now on." }
          : { ok: false, text: r.message },
      );
    });
  };

  return (
    <form className={`card card--roomy stack ${styles.form}`} onSubmit={submit}>
      <fieldset className="stack">
        <legend className={styles.legend}>What we may record</legend>
        <label className={styles.option}>
          <input type="checkbox" checked disabled />
          <span>
            <strong>Essential</strong>
            <span className={styles.hint}>
              Your cart, sign-in and security. Always on, because the shop can’t
              work without them.
            </span>
          </span>
        </label>
        <label className={styles.option}>
          <input
            type="checkbox"
            checked={analytics}
            onChange={(e) => {
              setAnalytics(e.target.checked);
              if (!e.target.checked) setPersonal(false);
            }}
          />
          <span>
            <strong>Shopping activity</strong>
            <span className={styles.hint}>
              Which products you view, save and add to your cart, so we can see
              what works and improve the shop.
            </span>
          </span>
        </label>
        <label className={styles.option}>
          <input
            type="checkbox"
            checked={personal}
            disabled={!analytics}
            aria-describedby="personal-hint"
            onChange={(e) => setPersonal(e.target.checked)}
          />
          <span>
            <strong>Suggestions for you</strong>
            <span id="personal-hint" className={styles.hint}>
              Use that activity to pick products for you when you’re signed in.
              Needs shopping activity. We never share your name, phone or email
              with the system that makes the suggestions.
            </span>
          </span>
        </label>
      </fieldset>
      <div className="cluster">
        <button type="submit" className="btn btn--inverse" disabled={pending}>
          {pending ? "Saving…" : "Save choices"}
        </button>
      </div>
      <p
        aria-live="polite"
        className={status && !status.ok ? styles.error : styles.hint}
      >
        {status?.text}
      </p>
    </form>
  );
}
