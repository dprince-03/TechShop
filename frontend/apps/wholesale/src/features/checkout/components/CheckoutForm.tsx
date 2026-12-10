"use client";

import Link from "next/link";
import { useActionState, useState } from "react";

import { formatKobo } from "@techshop/api-client";

import { Feedback, TransferDetails } from "@/features/business/components/Form";
import {
  OrderFields,
  type Address,
} from "@/features/business/components/OrderFields";

import { placeCartOrder, type CheckoutState } from "../actions";

type Business = { id: string; name: string; creditKobo: number };

/**
 * Who the order is for, where it goes and how it's paid. Members of a verified business order
 * for it (trade prices, approvals, credit); everyone else buys at retail as themselves.
 */
export function CheckoutForm({
  businesses,
  addresses,
  states,
  idempotencyKey,
  totalKobo,
  personalOrdersUrl,
}: {
  businesses: Business[];
  addresses: Address[];
  states: { code: string; name: string }[];
  idempotencyKey: string;
  totalKobo: number;
  /** Personal orders live in the market account. */
  personalOrdersUrl: string;
}) {
  const [state, action, pending] = useActionState(
    placeCartOrder,
    {} as CheckoutState,
  );
  const [businessId, setBusinessId] = useState(businesses[0]?.id ?? "");
  const [addressId, setAddressId] = useState(addresses[0]?.id ?? "new");
  // After a repricing round-trip, keep the address the server used (a new one is now saved).
  const [seen, setSeen] = useState(state);
  if (state !== seen) {
    setSeen(state);
    if (state.addressId) setAddressId(state.addressId);
  }
  const shownTotal = state.confirm?.totalKobo ?? totalKobo;
  const credit = businesses.find((b) => b.id === businessId)?.creditKobo ?? 0;

  if (state.ok)
    return (
      <div className="stack">
        <Feedback state={state} />
        <TransferDetails transfer={state.transfer} />
        <Link
          href={businessId ? `/account/${businessId}` : personalOrdersUrl}
          className="link link--arrow"
        >
          See your orders
        </Link>
      </div>
    );
  return (
    <form action={action} className="stack" noValidate>
      <Feedback state={state} />
      <input type="hidden" name="key" value={idempotencyKey} />
      <input type="hidden" name="shownTotal" value={shownTotal} />
      <input
        type="hidden"
        name="confirmHash"
        value={state.confirm?.priceHash ?? ""}
      />
      {businesses.length ? (
        <fieldset className="stack stack--sm">
          <legend className="field__label">Order for</legend>
          {businesses.map((b) => (
            <label key={b.id} className="cluster">
              <input
                type="radio"
                name="businessId"
                value={b.id}
                checked={businessId === b.id}
                onChange={() => setBusinessId(b.id)}
              />
              <span>{b.name}</span>
            </label>
          ))}
        </fieldset>
      ) : (
        <p className="text-sm text-muted">
          You’re buying at retail as yourself. Trade prices need a verified
          business account.
        </p>
      )}
      <OrderFields
        addresses={addresses}
        states={states}
        state={state}
        creditAvailable={Boolean(businessId) && credit >= shownTotal}
        addressId={addressId}
        onAddress={setAddressId}
      />
      <div>
        <button className="btn btn--primary btn--lg" disabled={pending}>
          {pending
            ? "Placing order…"
            : state.confirm
              ? `Confirm and place order (${formatKobo(shownTotal)})`
              : "Place order"}
        </button>
      </div>
    </form>
  );
}
