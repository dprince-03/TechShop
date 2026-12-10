"use client";

import { useEffect } from "react";

import { trackShelf } from "@/features/privacy/actions";

type Props = {
  surface: string;
  requestId?: string;
  strategy?: string;
  productIds: string[];
};

/**
 * Records what a recommendation shelf showed, once it has rendered (only with consent; the
 * server checks it again). Together with the click it is what the ranker learns from.
 */
export function TrackShelf({
  surface,
  requestId,
  strategy,
  productIds,
}: Props) {
  const ids = productIds.join(",");
  useEffect(() => {
    if (requestId && ids)
      void trackShelf(surface, requestId, strategy ?? "", ids.split(","));
  }, [surface, requestId, strategy, ids]);
  return null;
}
