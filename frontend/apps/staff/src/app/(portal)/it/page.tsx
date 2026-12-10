import { connection } from "next/server";

import { Status, Table, type Tone } from "@techshop/ui/components";

import { Figures } from "@/components/Figures";
import { PageHead } from "@/components/PageHead";
import { FlagControl, PullNow } from "@/features/it/Controls";
import { can, requireStaff } from "@/features/session/server";
import { bff } from "@/lib/bff";
import { formatDateTime } from "@/lib/format";

export const metadata = { title: "IT tools | TechShop Staff" };

const MODE: Record<string, { label: string; tone: Tone }> = {
  live: { label: "Live", tone: "success" },
  fake: { label: "Stand-in", tone: "info" },
  off: { label: "Off", tone: "neutral" },
};
const RUN_TONE: Record<string, Tone> = {
  imported: "success",
  up_to_date: "neutral",
  rejected: "warning",
  failed: "danger",
  running: "info",
};
const RUN_LABEL: Record<string, string> = {
  imported: "Imported",
  up_to_date: "Up to date",
  rejected: "Rejected",
  failed: "Failed",
  running: "Running",
};
const seconds = (s: number) =>
  s < 90
    ? `${Math.round(s)} s`
    : s < 5400
      ? `${Math.round(s / 60)} min`
      : `${Math.round(s / 3600)} h`;

export default async function ItPage() {
  await connection();
  const me = await requireStaff("it.flags");
  const api = await bff.api();
  const [flags, health] = await Promise.all([
    api.get("/api/v1/staff/it/flags", { init: { cache: "no-store" } }),
    api.get("/api/v1/staff/it/health", { init: { cache: "no-store" } }),
  ]);
  const failedJobs = (health.jobProblems ?? []).reduce((n, j) => n + j.jobs, 0);
  const recs = health.recommender;
  const active = recs.activeVersion;

  return (
    <div className="stack stack--lg">
      <PageHead
        title="IT tools"
        description={`Feature flags, connected services and system health (${health.environment}). Checked ${formatDateTime(health.checkedAt)}.`}
      />

      <Figures
        items={[
          {
            label: "Database",
            value: health.database.up ? "Up" : "Down",
            note: `${health.database.latencyMs} ms to answer`,
          },
          {
            label: "Jobs waiting",
            value: health.jobBacklog.waiting.toLocaleString("en-NG"),
            note: health.jobBacklog.waiting
              ? `Oldest waiting ${seconds(health.jobBacklog.oldestSeconds)}`
              : "Nothing queued",
          },
          {
            label: "Failed jobs (24 h)",
            value: failedJobs.toLocaleString("en-NG"),
            note: failedJobs ? "See the list below" : "None",
          },
          {
            label: "Events not yet sent",
            value: health.outbox.pending.toLocaleString("en-NG"),
            note: health.outbox.pending
              ? `Oldest ${seconds(health.outbox.oldestSeconds)}`
              : "All sent",
          },
        ]}
      />

      <section className="stack" aria-labelledby="flags-title">
        <h2 id="flags-title" className="text-xl">
          Feature flags
        </h2>
        <p className="text-sm text-muted">
          Read by the API on the server; a change reaches every server within 30
          seconds and is recorded in the audit log.
        </p>
        <Table
          caption="Feature flags"
          rows={flags ?? []}
          rowKey={(f) => f.key}
          empty={{
            title: "No flags",
            body: "Flags are added with the code that reads them.",
          }}
          columns={[
            {
              label: "Flag",
              cell: (f) => (
                <span className="stack" style={{ gap: 0 }}>
                  <code>{f.key}</code>
                  <span className="text-sm text-muted">{f.description}</span>
                </span>
              ),
            },
            {
              label: "State",
              cell: (f) => (
                <Status
                  label={f.enabled ? "On" : "Off"}
                  tone={f.enabled ? "success" : "neutral"}
                />
              ),
            },
            {
              label: "Last change",
              cell: (f) =>
                f.updatedBy
                  ? `${formatDateTime(f.updatedAt)} by ${f.updatedBy}`
                  : "Never changed",
            },
            {
              label: "",
              cell: (f) => <FlagControl flagKey={f.key} enabled={f.enabled} />,
            },
          ]}
        />
      </section>

      <section className="stack" aria-labelledby="int-title">
        <h2 id="int-title" className="text-xl">
          Connected services
        </h2>
        <p className="text-sm text-muted">
          From the server’s settings only. Keys and passwords are never shown
          here.
        </p>
        <Table
          caption="Connected services"
          rows={health.integrations ?? []}
          rowKey={(i) => i.name}
          columns={[
            { label: "Service", cell: (i) => i.name },
            { label: "Used for", cell: (i) => i.purpose },
            {
              label: "Provider",
              cell: (i) => <code>{i.provider || "none"}</code>,
            },
            {
              label: "Mode",
              cell: (i) => (
                <Status
                  label={MODE[i.mode]?.label ?? i.mode}
                  tone={MODE[i.mode]?.tone}
                />
              ),
            },
            {
              label: "Settings",
              cell: (i) =>
                i.configured ? (
                  <Status label="Complete" tone="success" />
                ) : (
                  <Status label="Missing settings" tone="danger" />
                ),
            },
          ]}
        />
      </section>

      <section className="stack" aria-labelledby="recs-title">
        <div className="cluster cluster--between">
          <h2 id="recs-title" className="text-xl">
            Recommender
          </h2>
          {recs.configured && can(me, "recs.manage") ? <PullNow /> : null}
        </div>
        <p className="text-sm">
          {!recs.configured
            ? "Not connected. Product shelves use the site's own rules."
            : active
              ? `Using results ${active.sourceVersion}, trained ${formatDateTime(active.trainedAt)}. ${
                  active.fresh
                    ? "Fresh."
                    : `Older than ${recs.staleAfter}, so shelves use the site's own rules until new results arrive.`
                }`
              : "Connected, but no results imported yet. Shelves use the site's own rules."}
        </p>
        <Table
          caption="Recent pulls"
          rows={recs.runs ?? []}
          rowKey={(r) => r.id}
          empty={{
            title: "No pulls yet",
            body: "Pulls run every hour once connected.",
          }}
          columns={[
            { label: "Started", cell: (r) => formatDateTime(r.startedAt) },
            {
              label: "Outcome",
              cell: (r) => (
                <Status
                  label={RUN_LABEL[r.status] ?? r.status}
                  tone={RUN_TONE[r.status]}
                />
              ),
            },
            { label: "Version", cell: (r) => r.sourceVersion ?? "—" },
            { label: "Rows", numeric: true, cell: (r) => r.rowsImported },
            { label: "Dropped", numeric: true, cell: (r) => r.rowsDropped },
            { label: "Detail", cell: (r) => r.detail ?? "" },
          ]}
        />
      </section>

      <section className="stack" aria-labelledby="jobs-title">
        <h2 id="jobs-title" className="text-xl">
          Failed jobs, last 24 hours
        </h2>
        <Table
          caption="Failed jobs by kind"
          rows={health.jobProblems ?? []}
          rowKey={(j) => `${j.kind}-${j.state}`}
          empty={{
            title: "No failed jobs",
            body: "Background work is running cleanly.",
          }}
          columns={[
            { label: "Job", cell: (j) => <code>{j.kind}</code> },
            {
              label: "State",
              cell: (j) =>
                j.state === "discarded" ? (
                  <Status label="Gave up" tone="danger" />
                ) : (
                  <Status label="Retrying" tone="warning" />
                ),
            },
            { label: "Jobs", numeric: true, cell: (j) => j.jobs },
            {
              label: "Last attempt",
              cell: (j) => formatDateTime(j.lastAttempt),
            },
          ]}
        />
      </section>
    </div>
  );
}
