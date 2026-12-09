"use client";

import { ActionButton } from "@/components/ActionButton";

import { pullRecommendations, setFlag } from "./actions";

export function FlagControl({
  flagKey,
  enabled,
}: {
  flagKey: string;
  enabled: boolean;
}) {
  return (
    <ActionButton
      label={enabled ? "Switch off" : "Switch on"}
      action={() => setFlag(flagKey, !enabled)}
    />
  );
}

export function PullNow() {
  return <ActionButton label="Pull results now" action={pullRecommendations} />;
}
