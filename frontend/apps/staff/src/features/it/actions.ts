"use server";

import { bff } from "@/lib/bff";
import { runStaffAction, type StaffResult } from "@/lib/actions";

const FLAG_KEY = /^[a-z0-9._-]{1,100}$/;

/** Switches a feature flag. The API checks it.flags and audits the change. */
export async function setFlag(
  key: string,
  enabled: boolean,
): Promise<StaffResult> {
  if (!FLAG_KEY.test(key)) return { ok: false, message: "Unknown flag." };
  return runStaffAction(
    async () =>
      (await bff.api({ refresh: true })).put("/api/v1/staff/it/flags/{key}", {
        path: { key },
        body: { enabled },
      }),
    enabled ? "Switched on." : "Switched off.",
  );
}

/** Asks the API to pull the recommender's latest results now (recs.manage). */
export async function pullRecommendations(): Promise<StaffResult> {
  let outcome = "";
  const res = await runStaffAction(async () => {
    const r = await (
      await bff.api({ refresh: true })
    ).post("/api/v1/staff/recommendations/pull", {});
    outcome =
      r.status === "imported"
        ? `Imported ${r.rowsImported.toLocaleString("en-NG")} rows from ${r.sourceVersion}.`
        : r.status === "up_to_date"
          ? "Already up to date."
          : `Not imported: ${r.detail ?? r.status}.`;
    return r;
  }, "Done.");
  return res.ok ? { ...res, message: outcome || res.message } : res;
}
