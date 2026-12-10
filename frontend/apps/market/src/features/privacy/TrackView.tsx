"use client";

import { useEffect } from "react";

import type { ShelfClick } from "@/features/recommendations/click";

import { trackView } from "./actions";

/**
 * Records one product view after the page has loaded, and the shelf click that led here if any
 * (only with consent; checked on the server).
 */
export function TrackView({
  productId,
  from,
}: {
  productId: string;
  from?: ShelfClick;
}) {
  const surface = from?.surface;
  const requestId = from?.requestId;
  const position = from?.position;
  useEffect(() => {
    void trackView(
      productId,
      surface && requestId && position !== undefined
        ? { surface, requestId, position }
        : undefined,
    );
  }, [productId, surface, requestId, position]);
  return null;
}
