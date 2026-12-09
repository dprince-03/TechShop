"use client";

import { useActionState } from "react";

import { Feedback, Field } from "@/features/b2b/components/Field";
import type { StaffResult } from "@/lib/actions";

import { addDocument, addPhoto } from "../actions";
import { DOCUMENTS } from "../labels";

export function PhotoForm({ carId }: { carId: string }) {
  const [state, action, pending] = useActionState<StaffResult, FormData>(
    addPhoto.bind(null, carId),
    {} as StaffResult,
  );
  return (
    <form action={action} className="stack stack--sm" noValidate>
      <Feedback state={state} />
      <div className="grid" style={{ ["--grid-min" as string]: "13rem" }}>
        <Field
          name="file"
          label="Photo"
          hint="JPG, PNG or WebP, up to 10 MB"
          state={state}
        >
          {(a) => (
            <input
              {...a}
              name="file"
              type="file"
              className="input"
              accept="image/jpeg,image/png,image/webp"
              required
            />
          )}
        </Field>
        <Field name="alt" label="Describe it (optional)" state={state}>
          {(a) => (
            <input
              {...a}
              name="alt"
              className="input"
              maxLength={200}
              placeholder="Front three-quarter view"
            />
          )}
        </Field>
      </div>
      <div>
        <button className="btn btn--secondary btn--sm" disabled={pending}>
          {pending ? "Uploading…" : "Add photo"}
        </button>
      </div>
    </form>
  );
}

export function DocumentForm({
  carId,
  required,
}: {
  carId: string;
  required: string[];
}) {
  const [state, action, pending] = useActionState<StaffResult, FormData>(
    addDocument.bind(null, carId),
    {} as StaffResult,
  );
  return (
    <form action={action} className="stack stack--sm" noValidate>
      <Feedback state={state} />
      <div className="grid" style={{ ["--grid-min" as string]: "13rem" }}>
        <Field name="kind" label="Paper" state={state}>
          {(a) => (
            <select
              {...a}
              name="kind"
              className="input"
              defaultValue={required[0] ?? ""}
            >
              <option value="">Choose…</option>
              {DOCUMENTS.map(([k, v]) => (
                <option key={k} value={k}>
                  {v}
                  {required.includes(k) ? " (required)" : ""}
                </option>
              ))}
            </select>
          )}
        </Field>
        <Field
          name="file"
          label="Scan or photo"
          hint="PDF, JPG or PNG, up to 10 MB"
          state={state}
        >
          {(a) => (
            <input
              {...a}
              name="file"
              type="file"
              className="input"
              accept="application/pdf,image/jpeg,image/png"
              required
            />
          )}
        </Field>
      </div>
      <div>
        <button className="btn btn--secondary btn--sm" disabled={pending}>
          {pending ? "Uploading…" : "Upload paper"}
        </button>
      </div>
    </form>
  );
}
