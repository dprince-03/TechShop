"use server";

import { redirect } from "next/navigation";

import type { Schema } from "@techshop/api-client";

import { bff } from "@/lib/bff";
import { runStaffAction, UUID, type StaffResult } from "@/lib/actions";

import {
  AREAS,
  BODY_TYPES,
  CONDITIONS,
  DOCUMENTS,
  FUELS,
  STATES,
} from "./labels";

const text = (form: FormData, key: string, max = 300) =>
  String(form.get(key) ?? "")
    .trim()
    .slice(0, max);

const oneOf = <T extends string>(
  list: readonly (readonly [T, string])[],
  v: string,
) => list.find(([k]) => k === v)?.[0];

const invalid = (errors: Record<string, string>): StaffResult => ({
  ok: false,
  message: "Check the highlighted fields.",
  errors,
});

/** Reads and checks the car form. Money is typed in naira and sent in kobo. */
function readCar(form: FormData): {
  car?: Schema<"CarInput">;
  errors: Record<string, string>;
} {
  const errors: Record<string, string> = {};
  const year = Number(text(form, "year", 4));
  const mileage = Number(text(form, "mileageKm", 9).replace(/[,\s]/g, ""));
  const price = Number(text(form, "price", 14).replace(/[,\s₦]/g, ""));
  const condition = oneOf(CONDITIONS, text(form, "condition"));
  const transmission =
    text(form, "transmission") === "manual" ? "manual" : "automatic";
  const stateCode = oneOf(STATES, text(form, "stateCode", 2));
  const make = text(form, "make", 60);
  const model = text(form, "model", 60);
  const city = text(form, "city", 80);
  const nextYear = new Date().getFullYear() + 1;
  if (make.length < 2) errors.make = "Enter the make.";
  if (!model) errors.model = "Enter the model.";
  if (!Number.isInteger(year) || year < 1980 || year > nextYear)
    errors.year = `A year from 1980 to ${nextYear}.`;
  if (!Number.isInteger(mileage) || mileage < 0)
    errors.mileageKm = "Whole kilometres.";
  if (!Number.isInteger(price) || price < 100_000)
    errors.price = "A price in naira (₦100,000 or more).";
  if (!condition) errors.condition = "Choose the condition.";
  if (!stateCode) errors.stateCode = "Choose the state.";
  if (city.length < 2) errors.city = "Enter the city or area.";
  if (Object.keys(errors).length) return { errors };
  return {
    errors,
    car: {
      make,
      model,
      year,
      trim: text(form, "trim", 60) || undefined,
      vin: text(form, "vin", 17).toUpperCase() || undefined,
      colour: text(form, "colour", 40) || undefined,
      bodyType: oneOf(BODY_TYPES, text(form, "bodyType")),
      fuelType: oneOf(FUELS, text(form, "fuelType")),
      transmission,
      condition: condition!,
      mileageKm: mileage,
      priceKobo: price * 100,
      stateCode: stateCode!,
      city,
      description: text(form, "description", 4000) || undefined,
      sellerId: UUID.test(text(form, "sellerId", 36))
        ? text(form, "sellerId", 36)
        : undefined,
    },
  };
}

export async function createCar(
  _prev: StaffResult,
  form: FormData,
): Promise<StaffResult> {
  const { car, errors } = readCar(form);
  if (!car) return invalid(errors);
  let id = "";
  const result = await runStaffAction(async () => {
    id = (
      await (
        await bff.api({ refresh: true })
      ).post("/api/v1/staff/cars", { body: car })
    ).id;
  }, "Draft saved.");
  if (result.ok && id) redirect(`/cars/${id}`);
  return result;
}

export async function updateCar(
  id: string,
  _prev: StaffResult,
  form: FormData,
): Promise<StaffResult> {
  if (!UUID.test(id)) return { ok: false, message: "Unknown car." };
  const { car, errors } = readCar(form);
  if (!car) return invalid(errors);
  return runStaffAction(
    async () =>
      (await bff.api({ refresh: true })).put("/api/v1/staff/cars/{id}", {
        path: { id },
        body: { ...car, sellerId: undefined },
      }),
    "Saved.",
  );
}

export async function setCarStatus(
  id: string,
  action: Schema<"StaffCarStatusRequest">["action"],
  note = "",
): Promise<StaffResult> {
  if (!UUID.test(id)) return { ok: false, message: "Unknown car." };
  const done: Record<typeof action, string> = {
    publish: "The car is on sale.",
    reserve: "Reserved for a buyer.",
    release: "Back on sale.",
    sell: "Marked sold. Open viewings were cancelled and the customers texted.",
    withdraw:
      "Taken off sale. Open viewings were cancelled and the customers texted.",
  };
  return runStaffAction(
    async () =>
      (await bff.api({ refresh: true })).post(
        "/api/v1/staff/cars/{id}/status",
        {
          path: { id },
          body: { action, note: note.trim().slice(0, 500) || undefined },
        },
      ),
    done[action],
  );
}

/** Uploads one file server-side through a presigned URL and returns its id once it's ready. */
async function upload(file: File, purpose: "car_image" | "car_document") {
  const api = await bff.api({ refresh: true });
  const up = await api.post("/api/v1/files/uploads", {
    body: {
      purpose,
      contentType: file.type,
      sizeBytes: file.size,
      name: file.name.slice(0, 200),
    },
  });
  const put = await fetch(up.uploadUrl, {
    method: "PUT",
    headers: { "Content-Type": file.type },
    body: file,
  });
  if (!put.ok) throw new Error("upload failed");
  await api.post("/api/v1/files/{id}/complete", {
    path: { id: up.fileId },
    body: {},
  });
  return { api, fileId: up.fileId };
}

const MAX_BYTES = 10 * 1024 * 1024;

function fileFrom(form: FormData, types: string[]): File | string {
  const f = form.get("file");
  if (!(f instanceof File) || f.size === 0) return "Choose a file.";
  if (!types.includes(f.type)) return "That file type isn’t accepted here.";
  if (f.size > MAX_BYTES) return "The file must be 10 MB or smaller.";
  return f;
}

export async function addPhoto(
  id: string,
  _prev: StaffResult,
  form: FormData,
): Promise<StaffResult> {
  if (!UUID.test(id)) return { ok: false, message: "Unknown car." };
  const file = fileFrom(form, ["image/jpeg", "image/png", "image/webp"]);
  if (typeof file === "string") return invalid({ file });
  return runStaffAction(async () => {
    const { api, fileId } = await upload(file, "car_image");
    await api.post("/api/v1/staff/cars/{id}/photos", {
      path: { id },
      body: { fileId, alt: text(form, "alt", 200) || undefined },
    });
  }, "Photo added.");
}

export async function removePhoto(
  id: string,
  photoId: string,
): Promise<StaffResult> {
  if (!UUID.test(id) || !UUID.test(photoId))
    return { ok: false, message: "Unknown photo." };
  return runStaffAction(
    async () =>
      (await bff.api({ refresh: true })).delete(
        "/api/v1/staff/cars/{id}/photos/{photoId}",
        {
          path: { id, photoId },
        },
      ),
    "Photo removed.",
  );
}

export async function addDocument(
  id: string,
  _prev: StaffResult,
  form: FormData,
): Promise<StaffResult> {
  if (!UUID.test(id)) return { ok: false, message: "Unknown car." };
  const kind = oneOf(DOCUMENTS, text(form, "kind"));
  if (!kind) return invalid({ kind: "Choose which paper this is." });
  const file = fileFrom(form, ["image/jpeg", "image/png", "application/pdf"]);
  if (typeof file === "string") return invalid({ file });
  return runStaffAction(async () => {
    const { api, fileId } = await upload(file, "car_document");
    await api.post("/api/v1/staff/cars/{id}/documents", {
      path: { id },
      body: { kind, fileId },
    });
  }, "Paper uploaded. Someone else must verify it.");
}

export async function verifyDocument(
  id: string,
  docId: string,
): Promise<StaffResult> {
  if (!UUID.test(id) || !UUID.test(docId))
    return { ok: false, message: "Unknown paper." };
  return runStaffAction(
    async () =>
      (await bff.api({ refresh: true })).post(
        "/api/v1/staff/cars/{id}/documents/{docId}/verify",
        {
          path: { id, docId },
          body: {},
        },
      ),
    "Paper verified.",
  );
}

export async function removeDocument(
  id: string,
  docId: string,
): Promise<StaffResult> {
  if (!UUID.test(id) || !UUID.test(docId))
    return { ok: false, message: "Unknown paper." };
  return runStaffAction(
    async () =>
      (await bff.api({ refresh: true })).delete(
        "/api/v1/staff/cars/{id}/documents/{docId}",
        {
          path: { id, docId },
        },
      ),
    "Paper removed.",
  );
}

/** Records an inspection: every area gets a result; anything but "good" needs a note. */
export async function inspectCar(
  id: string,
  _prev: StaffResult,
  form: FormData,
): Promise<StaffResult> {
  if (!UUID.test(id)) return { ok: false, message: "Unknown car." };
  const errors: Record<string, string> = {};
  const items = AREAS.map(([area]) => {
    const result = text(form, `result.${area}`) as "ok" | "attention" | "fail";
    const note = text(form, `note.${area}`, 500);
    if (!["ok", "attention", "fail"].includes(result))
      errors[`result.${area}`] = "Choose a result.";
    else if (result !== "ok" && !note)
      errors[`note.${area}`] = "Say what you found.";
    return { area, result, note: note || undefined };
  });
  if (Object.keys(errors).length) return invalid(errors);
  return runStaffAction(
    async () =>
      (await bff.api({ refresh: true })).post(
        "/api/v1/staff/cars/{id}/inspections",
        {
          path: { id },
          body: { items },
        },
      ),
    items.some((i) => i.result === "fail")
      ? "Inspection recorded: failed. The car is off sale."
      : "Inspection recorded.",
  );
}

export async function updateViewing(
  id: string,
  status: "confirmed" | "completed" | "no_show" | "cancelled",
  note = "",
): Promise<StaffResult> {
  if (!UUID.test(id)) return { ok: false, message: "Unknown viewing." };
  return runStaffAction(
    async () =>
      (await bff.api({ refresh: true })).post(
        "/api/v1/staff/cars/viewings/{id}",
        {
          path: { id },
          body: { status, note: note.trim().slice(0, 1000) || undefined },
        },
      ),
    status === "confirmed"
      ? "Confirmed. The customer has been texted."
      : status === "cancelled"
        ? "Cancelled. The customer has been texted."
        : "Updated.",
  );
}

export async function updateFinancing(
  id: string,
  status: "contacted" | "referred" | "closed",
  note = "",
): Promise<StaffResult> {
  if (!UUID.test(id)) return { ok: false, message: "Unknown enquiry." };
  return runStaffAction(
    async () =>
      (await bff.api({ refresh: true })).post(
        "/api/v1/staff/cars/financing/{id}",
        {
          path: { id },
          body: { status, note: note.trim().slice(0, 1000) || undefined },
        },
      ),
    "Updated.",
  );
}
