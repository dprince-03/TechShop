import type { Tone as StatusTone } from "@techshop/ui/components";

export const carStatusTone = (s: string): StatusTone =>
  s === "active"
    ? "success"
    : s === "reserved"
      ? "info"
      : s === "draft"
        ? "warning"
        : "neutral";

export const viewingTone = (s: string): StatusTone =>
  s === "requested"
    ? "warning"
    : s === "confirmed"
      ? "info"
      : s === "completed"
        ? "success"
        : "neutral";

export const financingTone = (s: string): StatusTone =>
  s === "new"
    ? "warning"
    : s === "contacted"
      ? "info"
      : s === "referred"
        ? "success"
        : "neutral";

export const CONDITIONS = [
  ["foreign_used", "Foreign used"],
  ["nigerian_used", "Nigerian used"],
  ["brand_new", "Brand new"],
] as const;

export const BODY_TYPES = [
  ["sedan", "Sedan"],
  ["suv", "SUV"],
  ["hatchback", "Hatchback"],
  ["pickup", "Pickup"],
  ["van", "Van"],
  ["coupe", "Coupe"],
  ["wagon", "Wagon"],
  ["bus", "Bus"],
] as const;

export const FUELS = [
  ["petrol", "Petrol"],
  ["diesel", "Diesel"],
  ["hybrid", "Hybrid"],
  ["electric", "Electric"],
  ["cng", "CNG"],
] as const;

export const DOCUMENTS = [
  ["proof_of_ownership", "Proof of ownership"],
  ["customs_papers", "Customs duty papers"],
  ["vehicle_licence", "Vehicle licence"],
  ["roadworthiness", "Roadworthiness certificate"],
  ["insurance", "Insurance certificate"],
] as const;

export const AREAS = [
  ["engine", "Engine"],
  ["gearbox", "Gearbox"],
  ["brakes", "Brakes"],
  ["suspension", "Suspension"],
  ["steering", "Steering"],
  ["body", "Body and paintwork"],
  ["electricals", "Electricals"],
  ["air_conditioning", "Air conditioning"],
  ["interior", "Interior"],
  ["tyres", "Tyres"],
  ["documents_vin", "Papers and VIN"],
] as const;

export const SLOTS: Record<string, string> = {
  morning: "Morning (9am–12pm)",
  afternoon: "Afternoon (12pm–3pm)",
  late_afternoon: "Late afternoon (3pm–6pm)",
};

export const INCOME: Record<string, string> = {
  under_250k: "Under ₦250k a month",
  "250k_500k": "₦250k to ₦500k",
  "500k_1m": "₦500k to ₦1m",
  "1m_3m": "₦1m to ₦3m",
  over_3m: "Over ₦3m",
};

export const labelOf = (
  list: readonly (readonly [string, string])[],
  v?: string,
) => list.find(([k]) => k === v)?.[1] ?? v ?? "";

/** Nigerian states with codes (the API stores the two-letter code). */
export const STATES = [
  ["AB", "Abia"],
  ["AD", "Adamawa"],
  ["AK", "Akwa Ibom"],
  ["AN", "Anambra"],
  ["BA", "Bauchi"],
  ["BY", "Bayelsa"],
  ["BE", "Benue"],
  ["BO", "Borno"],
  ["CR", "Cross River"],
  ["DE", "Delta"],
  ["EB", "Ebonyi"],
  ["ED", "Edo"],
  ["EK", "Ekiti"],
  ["EN", "Enugu"],
  ["FC", "FCT Abuja"],
  ["GO", "Gombe"],
  ["IM", "Imo"],
  ["JI", "Jigawa"],
  ["KD", "Kaduna"],
  ["KN", "Kano"],
  ["KT", "Katsina"],
  ["KE", "Kebbi"],
  ["KO", "Kogi"],
  ["KW", "Kwara"],
  ["LA", "Lagos"],
  ["NA", "Nasarawa"],
  ["NI", "Niger"],
  ["OG", "Ogun"],
  ["ON", "Ondo"],
  ["OS", "Osun"],
  ["OY", "Oyo"],
  ["PL", "Plateau"],
  ["RI", "Rivers"],
  ["SO", "Sokoto"],
  ["TA", "Taraba"],
  ["YO", "Yobe"],
  ["ZA", "Zamfara"],
] as const;
