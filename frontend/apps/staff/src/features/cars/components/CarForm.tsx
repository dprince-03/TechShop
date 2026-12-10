"use client";

import { useActionState, type CSSProperties } from "react";

import type { Schema } from "@techshop/api-client";

import { Feedback, Field } from "@/features/b2b/components/Field";
import type { StaffResult } from "@/lib/actions";

import { createCar, updateCar } from "../actions";
import { BODY_TYPES, CONDITIONS, FUELS, STATES } from "../labels";

type Car = Schema<"StaffCar">;
type Seller = Schema<"CarSeller">;

const grid = { "--grid-min": "13rem" } as CSSProperties;

/** New car (with seller) or edit of an unsold car. Condition can't change once it's on sale. */
export function CarForm({ car, sellers }: { car?: Car; sellers?: Seller[] }) {
  const [state, action, pending] = useActionState<StaffResult, FormData>(
    car ? updateCar.bind(null, car.id) : createCar,
    {} as StaffResult,
  );
  const live = car?.status === "active" || car?.status === "reserved";
  const select = (
    name: string,
    label: string,
    options: readonly (readonly [string, string])[],
    value?: string,
    opts: { blank?: string; disabled?: boolean } = {},
  ) => (
    <Field name={name} label={label} state={state}>
      {(a) => (
        <select
          {...a}
          name={name}
          className="input"
          defaultValue={value ?? ""}
          disabled={opts.disabled}
        >
          {opts.blank !== undefined ? (
            <option value="">{opts.blank}</option>
          ) : null}
          {options.map(([k, v]) => (
            <option key={k} value={k}>
              {v}
            </option>
          ))}
        </select>
      )}
    </Field>
  );
  const input = (
    name: string,
    label: string,
    value: string | number | undefined,
    props: React.InputHTMLAttributes<HTMLInputElement> = {},
  ) => (
    <Field name={name} label={label} state={state}>
      {(a) => (
        <input
          {...a}
          name={name}
          className="input"
          defaultValue={value ?? ""}
          {...props}
        />
      )}
    </Field>
  );

  return (
    <form action={action} className="stack" noValidate>
      <Feedback state={state} />
      {sellers ? (
        <div className="grid" style={grid}>
          {select(
            "sellerId",
            "Seller",
            sellers.map(
              (s) =>
                [
                  s.id,
                  s.type === "first_party" ? `${s.name} (TechShop)` : s.name,
                ] as const,
            ),
            sellers[0]?.id,
          )}
        </div>
      ) : null}
      <div className="grid" style={grid}>
        {input("make", "Make", car?.make, { maxLength: 60, required: true })}
        {input("model", "Model", car?.model, { maxLength: 60, required: true })}
        {input("trim", "Trim (optional)", car?.trim, { maxLength: 60 })}
        {input("year", "Year", car?.year, {
          inputMode: "numeric",
          maxLength: 4,
          required: true,
        })}
        {select("condition", "Condition", CONDITIONS, car?.condition, {
          disabled: live,
        })}
        {live ? (
          <input type="hidden" name="condition" value={car!.condition} />
        ) : null}
        {input("mileageKm", "Mileage (km)", car?.mileageKm, {
          inputMode: "numeric",
          required: true,
        })}
        {select(
          "transmission",
          "Gearbox",
          [
            ["automatic", "Automatic"],
            ["manual", "Manual"],
          ],
          car?.transmission,
        )}
        {select("fuelType", "Fuel", FUELS, car?.fuelType, { blank: "Not set" })}
        {select("bodyType", "Body type", BODY_TYPES, car?.bodyType, {
          blank: "Not set",
        })}
        {input("colour", "Colour (optional)", car?.colour, { maxLength: 40 })}
        {input("vin", "VIN (optional)", car?.vin, {
          maxLength: 17,
          autoCapitalize: "characters",
          spellCheck: false,
        })}
        {input("price", "Price (₦)", car ? car.priceKobo / 100 : undefined, {
          inputMode: "numeric",
          required: true,
        })}
        {select("stateCode", "State", STATES, car?.stateCode ?? "LA")}
        {input("city", "City or area", car?.city, {
          maxLength: 80,
          required: true,
        })}
      </div>
      <Field name="description" label="Description (optional)" state={state}>
        {(a) => (
          <textarea
            {...a}
            name="description"
            className="input"
            rows={4}
            maxLength={4000}
            defaultValue={car?.description ?? ""}
          />
        )}
      </Field>
      <div>
        <button className="btn btn--inverse" disabled={pending}>
          {pending ? "Saving…" : car ? "Save changes" : "Save draft"}
        </button>
      </div>
    </form>
  );
}
