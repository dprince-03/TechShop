"use client";

import { useEffect } from "react";

import { trackView } from "./actions";

/** Records one product view after the page has loaded (only with consent; checked on the server). */
export function TrackView({ productId }: { productId: string }) {
  useEffect(() => {
    void trackView(productId);
  }, [productId]);
  return null;
}
