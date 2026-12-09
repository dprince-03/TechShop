"use client";

import { useActionState } from "react";

import { Feedback } from "@/features/b2b/components/Field";
import type { StaffResult } from "@/lib/actions";

import { inspectCar } from "../actions";
import { AREAS } from "../labels";

import styles from "./Cars.module.css";

const RESULTS = [
  ["ok", "Good"],
  ["attention", "Needs attention"],
  ["fail", "Failed"],
] as const;

/** One row per area. A failed area takes a live car off sale, so the button says so. */
export function InspectionForm({ carId }: { carId: string }) {
  const [state, action, pending] = useActionState<StaffResult, FormData>(
    inspectCar.bind(null, carId),
    {} as StaffResult,
  );
  const err = state.errors ?? {};
  return (
    <form action={action} className="stack" noValidate>
      <Feedback state={state} />
      <div
        role="region"
        aria-label="Inspection areas"
        tabIndex={0}
        style={{ overflowX: "auto" }}
      >
        <table className={styles.table}>
          <caption className="visually-hidden">Result for each area</caption>
          <thead>
            <tr>
              <th scope="col">Area</th>
              {RESULTS.map(([, l]) => (
                <th key={l} scope="col">
                  {l}
                </th>
              ))}
              <th scope="col">Note</th>
            </tr>
          </thead>
          <tbody>
            {AREAS.map(([area, label]) => (
              <tr key={area}>
                <th scope="row">{label}</th>
                {RESULTS.map(([v, l]) => (
                  <td key={v}>
                    <input
                      type="radio"
                      name={`result.${area}`}
                      value={v}
                      defaultChecked={v === "ok"}
                      aria-label={`${label}: ${l}`}
                    />
                  </td>
                ))}
                <td>
                  <input
                    name={`note.${area}`}
                    className="input"
                    maxLength={500}
                    aria-label={`${label}: note`}
                    aria-invalid={err[`note.${area}`] ? true : undefined}
                  />
                  {err[`note.${area}`] ? (
                    <span className="field__error">{err[`note.${area}`]}</span>
                  ) : null}
                </td>
              </tr>
            ))}
          </tbody>
        </table>
      </div>
      <p className="text-sm text-muted">
        A failed area takes the car off sale and cancels its viewings.
      </p>
      <div>
        <button className="btn btn--inverse" disabled={pending}>
          {pending ? "Saving…" : "Record inspection"}
        </button>
      </div>
    </form>
  );
}
