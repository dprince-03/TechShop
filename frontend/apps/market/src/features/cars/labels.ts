import { formatMoney } from "@techshop/api-client";
import type { Schema } from "@techshop/api-client";

export type CarCard = Schema<"PublicCarCard">;
export type CarDetail = Schema<"PublicCar">;

export const conditionLabel: Record<string, string> = {
  brand_new: "Brand new",
  foreign_used: "Foreign used",
  nigerian_used: "Nigerian used",
};

export const bodyTypeLabel: Record<string, string> = {
  sedan: "Sedan",
  suv: "SUV",
  hatchback: "Hatchback",
  pickup: "Pickup",
  van: "Van",
  coupe: "Coupe",
  wagon: "Wagon",
  bus: "Bus",
};

export const transmissionLabel: Record<string, string> = {
  automatic: "Automatic",
  manual: "Manual",
};

export const fuelLabel: Record<string, string> = {
  petrol: "Petrol",
  diesel: "Diesel",
  hybrid: "Hybrid",
  electric: "Electric",
  cng: "CNG",
};

/** Paper kinds TechShop checks (names match the API's document kinds). */
export const documentLabel: Record<string, string> = {
  customs_papers: "Customs duty papers",
  proof_of_ownership: "Proof of ownership",
  vehicle_licence: "Vehicle licence",
  roadworthiness: "Roadworthiness certificate",
  insurance: "Insurance certificate",
};

export const inspectionAreaLabel: Record<string, string> = {
  engine: "Engine",
  gearbox: "Gearbox",
  brakes: "Brakes",
  suspension: "Suspension",
  steering: "Steering",
  body: "Body and paintwork",
  electricals: "Electricals",
  air_conditioning: "Air conditioning",
  interior: "Interior",
  tyres: "Tyres",
  documents_vin: "Papers and VIN",
};

export const inspectionResultLabel: Record<string, string> = {
  ok: "Good",
  attention: "Needs attention",
  fail: "Failed",
};

export const sortOptions = [
  { value: "newest", label: "Newest" },
  { value: "price_asc", label: "Price: low to high" },
  { value: "price_desc", label: "Price: high to low" },
  { value: "year_desc", label: "Year: newest first" },
  { value: "mileage_asc", label: "Mileage: lowest first" },
] as const;

export const slotOptions = [
  { value: "morning", label: "Morning (9am–12pm)" },
  { value: "afternoon", label: "Afternoon (12pm–3pm)" },
  { value: "late_afternoon", label: "Late afternoon (3pm–6pm)" },
] as const;

export const incomeOptions = [
  { value: "under_250k", label: "Under ₦250,000 a month" },
  { value: "250k_500k", label: "₦250,000 to ₦500,000" },
  { value: "500k_1m", label: "₦500,000 to ₦1 million" },
  { value: "1m_3m", label: "₦1 million to ₦3 million" },
  { value: "over_3m", label: "Over ₦3 million" },
] as const;

export const label = (map: Record<string, string>, v?: string) =>
  v ? (map[v] ?? v) : "";

export const formatMileage = (km: number) => `${km.toLocaleString("en-NG")} km`;

export const price = (kobo: number) =>
  formatMoney({ amount: kobo, currency: "NGN" });
