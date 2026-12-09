"use client";

import Link from "next/link";
import { useState, useTransition } from "react";

import { saveChoices } from "./actions";
import styles from "./Privacy.module.css";

/**
 * Asks once per browser. Both answers are one click and equally prominent (no nudging); the
 * shop works the same either way, apart from suggestions based on what you've viewed.
 */
export function ConsentBanner() {
  const [hidden, setHidden] = useState(false);
  const [error, setError] = useState("");
  const [pending, start] = useTransition();
  if (hidden) return null;

  const choose = (yes: boolean) =>
    start(async () => {
      const r = await saveChoices({ analytics: yes, personalisation: yes });
      if (r.ok) setHidden(true);
      else setError(r.message);
    });

  return (
    <section
      className={styles.banner}
      aria-labelledby="privacy-banner-title"
      role="region"
    >
      <div className={`container ${styles.bannerInner}`}>
        <div
          className="stack"
          style={{ ["--stack-gap" as string]: "var(--space-1)" }}
        >
          <h2 id="privacy-banner-title" className={styles.bannerTitle}>
            Your privacy choices
          </h2>
          <p className={styles.bannerText}>
            Cookies that keep the shop working (your cart and sign-in) are
            always on. With your permission we also record which products you
            view, to improve the shop and to suggest products for you. You can
            change this at any time from{" "}
            <Link href="/privacy-choices" className="link">
              Privacy choices
            </Link>
            .
          </p>
          {error ? (
            <p role="alert" className={styles.error}>
              {error}
            </p>
          ) : null}
        </div>
        <div className={`cluster ${styles.bannerActions}`}>
          <button
            type="button"
            className="btn btn--inverse"
            disabled={pending}
            onClick={() => choose(true)}
          >
            Allow
          </button>
          <button
            type="button"
            className="btn btn--inverse"
            disabled={pending}
            onClick={() => choose(false)}
          >
            Essential only
          </button>
        </div>
      </div>
    </section>
  );
}
