"use client";

import { useActionState } from "react";

import { ActionButton } from "@/components/ActionButton";
import { Feedback, Field } from "@/features/b2b/components/Field";
import type { StaffResult } from "@/lib/actions";

import { addTill, closeShift, openShift, setTillStatus } from "../actions";

/** Pick a free till and declare the cash already in the drawer. */
export function OpenShiftForm({
  tills,
}: {
  tills: { id: string; label: string; storeName: string }[];
}) {
  const [state, action, pending] = useActionState(openShift, {} as StaffResult);
  return (
    <form action={action} className="card card--roomy stack" noValidate>
      <Feedback state={state} />
      <Field name="tillId" label="Till" state={state}>
        {(a) => (
          <select {...a} name="tillId" className="input" defaultValue="">
            <option value="" disabled>
              Choose a till
            </option>
            {tills.map((t) => (
              <option key={t.id} value={t.id}>
                {t.storeName}, {t.label}
              </option>
            ))}
          </select>
        )}
      </Field>
      <Field
        name="float"
        label="Opening float (₦)"
        hint="The cash in the drawer before your first sale"
        state={state}
      >
        {(a) => (
          <input
            {...a}
            name="float"
            className="input"
            inputMode="decimal"
            autoComplete="off"
            placeholder="0"
            style={{ maxWidth: "12rem" }}
          />
        )}
      </Field>
      <div>
        <button
          type="submit"
          className="btn btn--primary"
          disabled={pending || tills.length === 0}
        >
          {pending ? "Opening…" : "Open shift"}
        </button>
      </div>
    </form>
  );
}

/** Count the drawer without seeing what it should hold, then close the shift. */
export function CloseShiftForm({ id }: { id: string }) {
  const [state, action, pending] = useActionState(
    closeShift.bind(null, id),
    {} as StaffResult,
  );
  return (
    <form action={action} className="card card--roomy stack" noValidate>
      <Feedback state={state} />
      <p className="text-sm text-muted">
        Count every note and coin in the drawer, float included. The expected
        amount is shown only after you close, so the count stays honest. Any
        difference is posted to the accounts.
      </p>
      <Field name="counted" label="Cash counted (₦)" state={state}>
        {(a) => (
          <input
            {...a}
            name="counted"
            className="input"
            inputMode="decimal"
            autoComplete="off"
            style={{ maxWidth: "12rem" }}
          />
        )}
      </Field>
      <Field
        name="note"
        label="Note (optional)"
        hint="For example, why the drawer is short"
        state={state}
      >
        {(a) => (
          <textarea
            {...a}
            name="note"
            className="input"
            rows={2}
            maxLength={500}
          />
        )}
      </Field>
      <div>
        <button type="submit" className="btn btn--inverse" disabled={pending}>
          {pending ? "Closing…" : "Close shift"}
        </button>
      </div>
    </form>
  );
}

export function AddTillForm({
  stores,
}: {
  stores: { id: string; name: string }[];
}) {
  const [state, action, pending] = useActionState(addTill, {} as StaffResult);
  return (
    <form action={action} className="card card--roomy stack" noValidate>
      <Feedback state={state} />
      <Field name="storeId" label="Store" state={state}>
        {(a) => (
          <select {...a} name="storeId" className="input" defaultValue="">
            <option value="" disabled>
              Choose a store
            </option>
            {stores.map((s) => (
              <option key={s.id} value={s.id}>
                {s.name}
              </option>
            ))}
          </select>
        )}
      </Field>
      <Field name="label" label="Till name" state={state}>
        {(a) => (
          <input
            {...a}
            name="label"
            className="input"
            maxLength={40}
            placeholder="Till 3"
            style={{ maxWidth: "16rem" }}
          />
        )}
      </Field>
      <div>
        <button type="submit" className="btn btn--inverse" disabled={pending}>
          {pending ? "Adding…" : "Add till"}
        </button>
      </div>
    </form>
  );
}

export function TillStatusButton({
  id,
  status,
}: {
  id: string;
  status: string;
}) {
  return status === "active" ? (
    <ActionButton
      label="Retire"
      variant="ghost"
      confirm="Retire this till? No one can open a shift on it until it is brought back."
      action={() => setTillStatus(id, "retired")}
    />
  ) : (
    <ActionButton
      label="Bring back"
      action={() => setTillStatus(id, "active")}
    />
  );
}

export function PrintButton() {
  return (
    <button
      type="button"
      className="btn btn--secondary"
      onClick={() => window.print()}
    >
      Print receipt
    </button>
  );
}
