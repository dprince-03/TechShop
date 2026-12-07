"use client";

import { useActionState, useState } from "react";

import { ActionButton } from "@/components/ActionButton";
import { Feedback, Field } from "@/features/b2b/components/Field";
import type { StaffResult } from "@/lib/actions";

import { createSupplier, setSupplierStatus } from "../actions";

export function SupplierForm() {
  const [state, action, pending] = useActionState(
    createSupplier,
    {} as StaffResult,
  );
  return (
    <form action={action} className="stack" noValidate>
      <Feedback state={state} />
      <div className="grid" style={{ ["--grid-min" as string]: "13rem" }}>
        <Field name="name" label="Name" state={state}>
          {(a) => (
            <input
              {...a}
              name="name"
              className="input"
              maxLength={120}
              required
            />
          )}
        </Field>
        <Field name="rcNumber" label="RC number (optional)" state={state}>
          {(a) => (
            <input {...a} name="rcNumber" className="input" maxLength={20} />
          )}
        </Field>
        <Field name="contactName" label="Contact (optional)" state={state}>
          {(a) => (
            <input
              {...a}
              name="contactName"
              className="input"
              maxLength={120}
            />
          )}
        </Field>
        <Field name="phone" label="Phone (optional)" state={state}>
          {(a) => (
            <input
              {...a}
              name="phone"
              className="input"
              type="tel"
              maxLength={20}
            />
          )}
        </Field>
        <Field name="email" label="Email (optional)" state={state}>
          {(a) => (
            <input
              {...a}
              name="email"
              className="input"
              type="email"
              maxLength={254}
            />
          )}
        </Field>
      </div>
      <button className="btn btn--secondary" disabled={pending}>
        {pending ? "Adding…" : "Add supplier"}
      </button>
    </form>
  );
}

export function SupplierStatus({ id, status }: { id: string; status: string }) {
  const [reason, setReason] = useState("");
  const noted = reason.trim().length >= 3;
  return (
    <div className="cluster">
      <input
        className="input"
        aria-label="Reason"
        placeholder="Reason"
        value={reason}
        maxLength={300}
        onChange={(e) => setReason(e.target.value)}
        style={{ maxWidth: "12rem" }}
      />
      {status !== "active" ? (
        <ActionButton
          label="Reactivate"
          disabled={!noted}
          action={() => setSupplierStatus(id, "active", reason)}
        />
      ) : null}
      {status === "active" ? (
        <ActionButton
          label="Hold"
          disabled={!noted}
          action={() => setSupplierStatus(id, "on_hold", reason)}
        />
      ) : null}
      {status !== "inactive" ? (
        <ActionButton
          label="Retire"
          variant="ghost"
          disabled={!noted}
          action={() => setSupplierStatus(id, "inactive", reason)}
        />
      ) : null}
    </div>
  );
}
