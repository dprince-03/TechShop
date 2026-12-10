"use client";

import { useActionState } from "react";

import type { StaffResult } from "@/lib/actions";

import { addCompatibility } from "../actions";

/** Adds an accessory to the device's "fits" list by slug (as shown in the product's URL). */
export function FitsForm({ deviceId }: { deviceId: string }) {
  const [state, action, pending] = useActionState(
    addCompatibility.bind(null, deviceId),
    null as StaffResult | null,
  );
  const error = state?.errors?.accessorySlug;
  return (
    <form action={action} className="stack stack--sm" noValidate>
      {state ? (
        <p
          className={`alert ${state.ok ? "alert--success" : "alert--error"}`}
          role="status"
        >
          {state.message}
        </p>
      ) : null}
      <div className="cluster">
        <label className="field" style={{ flex: "1 1 18rem" }}>
          <span className="field__label">Accessory slug</span>
          <span className="field__hint" id="fits-hint">
            The last part of its product URL, e.g. pulse-buds-pro
          </span>
          <input
            name="accessorySlug"
            className="input"
            required
            maxLength={200}
            autoComplete="off"
            aria-describedby={error ? "fits-error fits-hint" : "fits-hint"}
            aria-invalid={error ? true : undefined}
          />
          {error ? (
            <span className="field__error" id="fits-error">
              {error}
            </span>
          ) : null}
        </label>
        <button
          className="btn btn--inverse"
          style={{ alignSelf: "flex-end" }}
          disabled={pending}
        >
          {pending ? "Adding…" : "Add accessory"}
        </button>
      </div>
    </form>
  );
}
