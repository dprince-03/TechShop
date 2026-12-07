"use client";

import { useState } from "react";

import { ActionButton } from "@/components/ActionButton";

import { assignManager, setBusinessStatus } from "../actions";

/** Verify or reject a new business; suspend or reactivate an active one. */
export function BusinessStatusControls({
  id,
  status,
}: {
  id: string;
  status: string;
}) {
  const [reason, setReason] = useState("");
  const noted = reason.trim().length >= 3;
  return (
    <div className="stack">
      <div className="field">
        <label htmlFor="biz-reason" className="field__label">
          Reason{" "}
          <span className="text-muted">
            (required to reject or suspend; the business sees it)
          </span>
        </label>
        <input
          id="biz-reason"
          className="input"
          maxLength={300}
          value={reason}
          onChange={(e) => setReason(e.target.value)}
        />
      </div>
      <div className="cluster">
        {status === "pending_verification" ? (
          <>
            <ActionButton
              label="Verify"
              variant="inverse"
              action={() => setBusinessStatus(id, "active", reason)}
            />
            <ActionButton
              label="Reject"
              variant="ghost"
              disabled={!noted}
              confirm="Reject this business?"
              action={() => setBusinessStatus(id, "rejected", reason)}
            />
          </>
        ) : null}
        {status === "active" ? (
          <ActionButton
            label="Suspend"
            variant="ghost"
            disabled={!noted}
            confirm="Suspend this business? Its members can’t order until it’s reactivated."
            action={() => setBusinessStatus(id, "suspended", reason)}
          />
        ) : null}
        {status === "suspended" ? (
          <ActionButton
            label="Reactivate"
            variant="inverse"
            action={() => setBusinessStatus(id, "active", reason)}
          />
        ) : null}
      </div>
    </div>
  );
}

/** Choose who looks after the account. */
export function ManagerSelect({
  id,
  current,
  managers,
}: {
  id: string;
  current?: string;
  managers: { id: string; name: string }[];
}) {
  const [value, setValue] = useState(current ?? "");
  return (
    <div className="cluster">
      <label className="field">
        <span className="field__label">Account manager</span>
        <select
          className="input"
          value={value}
          onChange={(e) => setValue(e.target.value)}
        >
          <option value="">Nobody</option>
          {managers.map((m) => (
            <option key={m.id} value={m.id}>
              {m.name}
            </option>
          ))}
        </select>
      </label>
      <ActionButton
        label="Save"
        disabled={value === (current ?? "")}
        action={() => assignManager(id, value)}
      />
    </div>
  );
}
