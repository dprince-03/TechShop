"use client";

import { useState, useTransition } from "react";

import type { ActionState } from "@techshop/bff";

import { acceptInvite } from "../actions";
import { Feedback } from "./Form";

export function InviteAccept({ token }: { token: string }) {
  const [result, setResult] = useState<ActionState>({});
  const [pending, start] = useTransition();
  return (
    <div className="stack">
      <Feedback state={result} />
      <div>
        <button
          type="button"
          className="btn btn--primary"
          disabled={pending}
          onClick={() =>
            start(async () => setResult(await acceptInvite(token)))
          }
        >
          {pending ? "Joining…" : "Accept and join"}
        </button>
      </div>
    </div>
  );
}
