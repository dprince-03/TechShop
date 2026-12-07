"use client";

import { useActionState, useState, useTransition } from "react";

import type { ActionState } from "@techshop/bff";

import {
  inviteMember,
  removeMember,
  resendInvite,
  revokeInvite,
  setMember,
} from "../actions";
import { Feedback, Field } from "./Form";

const ROLE_HELP =
  "Admins manage the account and team; approvers approve orders above a buyer’s limit; buyers order up to their limit.";

export function InviteForm({ businessId }: { businessId: string }) {
  const [state, action, pending] = useActionState(
    inviteMember.bind(null, businessId),
    {} as ActionState & { link?: string },
  );
  return (
    <form action={action} className="stack" noValidate>
      <Feedback state={state} />
      {state.link ? (
        <p className="text-sm">
          Development only, invitation link:{" "}
          <a className="link" href={state.link}>
            {state.link}
          </a>
        </p>
      ) : null}
      <div className="grid" style={{ ["--grid-min" as string]: "13rem" }}>
        <Field name="contact" label="Phone or email" state={state}>
          {(a) => <input {...a} className="input" autoComplete="off" />}
        </Field>
        <Field name="role" label="Role" hint={ROLE_HELP} state={state}>
          {(a) => (
            <select {...a} className="input" defaultValue="buyer">
              <option value="buyer">Buyer</option>
              <option value="approver">Approver</option>
              <option value="admin">Admin</option>
            </select>
          )}
        </Field>
        <Field
          name="limit"
          label="Order limit (₦)"
          optional
          hint="Orders above it need an approver"
          state={state}
        >
          {(a) => <input {...a} className="input" inputMode="decimal" />}
        </Field>
      </div>
      <div>
        <button className="btn btn--inverse" disabled={pending}>
          {pending ? "Inviting…" : "Send invitation"}
        </button>
      </div>
    </form>
  );
}

/** Change a member's role and limit, or remove them (or leave, for yourself). */
export function MemberRow({
  businessId,
  userId,
  role,
  limitNaira,
  isMe,
  canManage,
}: {
  businessId: string;
  userId: string;
  role: string;
  limitNaira?: number;
  isMe: boolean;
  canManage: boolean;
}) {
  const [r, setR] = useState(role);
  const [limit, setLimit] = useState(limitNaira ? String(limitNaira) : "");
  const [result, setResult] = useState<ActionState>({});
  const [pending, start] = useTransition();
  return (
    <div className="stack stack--sm">
      <Feedback state={result} />
      <div className="cluster">
        {canManage ? (
          <>
            <select
              className="input"
              aria-label="Role"
              value={r}
              onChange={(e) => setR(e.target.value)}
              style={{ maxWidth: "10rem" }}
            >
              <option value="buyer">Buyer</option>
              <option value="approver">Approver</option>
              <option value="admin">Admin</option>
            </select>
            <input
              className="input"
              aria-label="Order limit in naira"
              placeholder="Limit (₦)"
              inputMode="decimal"
              value={limit}
              onChange={(e) => setLimit(e.target.value)}
              style={{ maxWidth: "9rem" }}
            />
            <button
              type="button"
              className="btn btn--secondary btn--sm"
              disabled={pending}
              onClick={() =>
                start(async () =>
                  setResult(await setMember(businessId, userId, r, limit)),
                )
              }
            >
              Save
            </button>
          </>
        ) : null}
        {canManage || isMe ? (
          <button
            type="button"
            className="btn btn--ghost btn--sm"
            disabled={pending}
            onClick={() => {
              if (
                window.confirm(
                  isMe ? "Leave this business?" : "Remove this member?",
                )
              )
                start(async () =>
                  setResult(await removeMember(businessId, userId)),
                );
            }}
          >
            {isMe ? "Leave" : "Remove"}
          </button>
        ) : null}
      </div>
    </div>
  );
}

export function InviteRow({
  businessId,
  inviteId,
}: {
  businessId: string;
  inviteId: string;
}) {
  const [result, setResult] = useState<ActionState>({});
  const [pending, start] = useTransition();
  return (
    <div className="stack stack--sm">
      <Feedback state={result} />
      <div className="cluster">
        <button
          type="button"
          className="btn btn--secondary btn--sm"
          disabled={pending}
          onClick={() =>
            start(async () =>
              setResult(await resendInvite(businessId, inviteId)),
            )
          }
        >
          Send again
        </button>
        <button
          type="button"
          className="btn btn--ghost btn--sm"
          disabled={pending}
          onClick={() =>
            start(async () =>
              setResult(await revokeInvite(businessId, inviteId)),
            )
          }
        >
          Cancel
        </button>
      </div>
    </div>
  );
}
