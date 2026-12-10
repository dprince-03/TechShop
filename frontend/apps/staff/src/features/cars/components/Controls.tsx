"use client";

import { useState } from "react";

import { ActionButton } from "@/components/ActionButton";

import {
  removeDocument,
  removePhoto,
  setCarStatus,
  updateFinancing,
  updateViewing,
  verifyDocument,
} from "../actions";

/** The moves allowed from each status (the API enforces the same). */
export function CarStatusControls({
  id,
  status,
  ready,
}: {
  id: string;
  status: string;
  ready: boolean;
}) {
  const [note, setNote] = useState("");
  const offSale = status === "draft" || status === "withdrawn";
  return (
    <div className="cluster">
      {offSale ? (
        <ActionButton
          label="Publish"
          variant="inverse"
          disabled={!ready}
          action={() => setCarStatus(id, "publish")}
        />
      ) : null}
      {status === "active" ? (
        <ActionButton
          label="Reserve"
          action={() => setCarStatus(id, "reserve")}
        />
      ) : null}
      {status === "reserved" ? (
        <ActionButton
          label="Back on sale"
          action={() => setCarStatus(id, "release")}
        />
      ) : null}
      {status === "active" || status === "reserved" ? (
        <ActionButton
          label="Mark sold"
          variant="inverse"
          confirm="Mark this car sold? Open viewings will be cancelled."
          action={() => setCarStatus(id, "sell", note)}
        />
      ) : null}
      {status !== "sold" && status !== "withdrawn" ? (
        <>
          <input
            className="input"
            aria-label="Note (optional)"
            placeholder="Note (optional)"
            value={note}
            maxLength={500}
            onChange={(e) => setNote(e.target.value)}
            style={{ maxWidth: "14rem" }}
          />
          <ActionButton
            label="Withdraw"
            variant="ghost"
            confirm="Take this car off sale? Open viewings will be cancelled."
            action={() => setCarStatus(id, "withdraw", note)}
          />
        </>
      ) : null}
    </div>
  );
}

export function RemovePhoto({
  carId,
  photoId,
}: {
  carId: string;
  photoId: string;
}) {
  return (
    <ActionButton
      label="Remove"
      variant="ghost"
      action={() => removePhoto(carId, photoId)}
    />
  );
}

export function DocumentControls({
  carId,
  docId,
  verified,
}: {
  carId: string;
  docId: string;
  verified: boolean;
}) {
  if (verified) return null;
  return (
    <div className="cluster">
      <ActionButton
        label="Verify"
        action={() => verifyDocument(carId, docId)}
      />
      <ActionButton
        label="Remove"
        variant="ghost"
        action={() => removeDocument(carId, docId)}
      />
    </div>
  );
}

export function ViewingControls({
  id,
  status,
}: {
  id: string;
  status: string;
}) {
  const [note, setNote] = useState("");
  if (status !== "requested" && status !== "confirmed") return null;
  return (
    <div className="cluster">
      <input
        className="input"
        aria-label="Note (optional)"
        placeholder="Note"
        value={note}
        maxLength={1000}
        onChange={(e) => setNote(e.target.value)}
        style={{ maxWidth: "10rem" }}
      />
      {status === "requested" ? (
        <ActionButton
          label="Confirm"
          action={() => updateViewing(id, "confirmed", note)}
        />
      ) : (
        <>
          <ActionButton
            label="Seen"
            action={() => updateViewing(id, "completed", note)}
          />
          <ActionButton
            label="No-show"
            action={() => updateViewing(id, "no_show", note)}
          />
        </>
      )}
      <ActionButton
        label="Cancel"
        variant="ghost"
        action={() => updateViewing(id, "cancelled", note)}
      />
    </div>
  );
}

export function FinancingControls({
  id,
  status,
  consent,
}: {
  id: string;
  status: string;
  consent: boolean;
}) {
  const [note, setNote] = useState("");
  if (status === "closed") return null;
  return (
    <div className="cluster">
      <input
        className="input"
        aria-label="Note (optional)"
        placeholder="Note"
        value={note}
        maxLength={1000}
        onChange={(e) => setNote(e.target.value)}
        style={{ maxWidth: "10rem" }}
      />
      {status === "new" ? (
        <ActionButton
          label="Contacted"
          action={() => updateFinancing(id, "contacted", note)}
        />
      ) : null}
      {status === "contacted" ? (
        <ActionButton
          label="Refer to partner"
          disabled={!consent}
          action={() => updateFinancing(id, "referred", note)}
        />
      ) : null}
      <ActionButton
        label="Close"
        variant="ghost"
        action={() => updateFinancing(id, "closed", note)}
      />
    </div>
  );
}
