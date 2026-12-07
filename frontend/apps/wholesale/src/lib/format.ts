export { formatKobo } from "@techshop/api-client";

const date = new Intl.DateTimeFormat("en-NG", {
  dateStyle: "medium",
  timeZone: "Africa/Lagos",
});
const dateTime = new Intl.DateTimeFormat("en-NG", {
  dateStyle: "medium",
  timeStyle: "short",
  timeZone: "Africa/Lagos",
});

export const formatDate = (iso?: string | null) =>
  iso ? date.format(new Date(iso)) : "—";
export const formatDateTime = (iso?: string | null) =>
  iso ? dateTime.format(new Date(iso)) : "—";
