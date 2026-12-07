import { notFound } from "next/navigation";
import { connection } from "next/server";

import { ApiError } from "@techshop/api-client";
import { Status, Table, humanise } from "@techshop/ui/components";

import { Details } from "@/components/Details";
import { Figures } from "@/components/Figures";
import { PageHead } from "@/components/PageHead";
import {
  BusinessStatusControls,
  ManagerSelect,
} from "@/features/b2b/components/BusinessControls";
import {
  CreditDecision,
  CreditStatusControls,
  ProposeCreditForm,
} from "@/features/b2b/components/CreditControls";
import { RecordPaymentForm } from "@/features/b2b/components/RecordPaymentForm";
import { accountManagers, businessDetail } from "@/features/b2b/server";
import { statusTone } from "@/features/b2b/status";
import { can, requireStaff } from "@/features/session/server";
import { formatDate, formatDateTime, formatKobo } from "@/lib/format";

export const metadata = { title: "Business | TechShop Staff" };

const lagosToday = () =>
  new Intl.DateTimeFormat("en-CA", { timeZone: "Africa/Lagos" }).format(
    new Date(),
  );

export default async function BusinessPage(
  props: PageProps<"/b2b/businesses/[id]">,
) {
  await connection();
  const me = await requireStaff("business.view");
  const { id } = await props.params;
  const {
    business: b,
    credit: c,
    receipts,
  } = await businessDetail(id).catch((e) => {
    if (e instanceof ApiError && (e.status === 404 || e.status === 422))
      notFound();
    throw e;
  });
  const managers =
    can(me, "business.credit_approve") || can(me, "admin.users")
      ? await accountManagers().catch(() => [])
      : [];
  const verified = b.status === "active" || b.status === "suspended";
  return (
    <div className="stack stack--lg">
      <PageHead
        title={b.legalName}
        description={
          <>
            <Status label={humanise(b.status)} tone={statusTone(b.status)} /> ·{" "}
            {humanise(b.type)} · registered {formatDate(b.createdAt)}
          </>
        }
      />

      <div className="grid" style={{ ["--grid-min" as string]: "22rem" }}>
        <section aria-labelledby="biz-title" className="card stack">
          <h2 id="biz-title" className="text-xl">
            Details
          </h2>
          <Details
            items={[
              ["RC number", b.rcNumber],
              ["TIN", b.tin],
              ["Size", b.sizeBand ? humanise(b.sizeBand) : undefined],
              ["Email", b.email],
              ["Phone", b.phone],
              [
                "Address",
                [b.addressLine, b.city, b.stateCode].filter(Boolean).join(", "),
              ],
              [
                "Verified",
                b.verifiedAt ? formatDateTime(b.verifiedAt) : undefined,
              ],
              ["Status note", b.statusReason],
              ["Account manager", b.accountManager ?? "Nobody"],
            ]}
          />
          {managers.length ? (
            <ManagerSelect
              id={b.id}
              current={b.accountManagerId}
              managers={managers}
            />
          ) : null}
        </section>

        <section aria-labelledby="status-title" className="card stack">
          <h2 id="status-title" className="text-xl">
            Verification
          </h2>
          {b.status === "pending_verification" ? (
            <p className="text-sm text-muted">
              Check the RC number on the CAC register and the documents the
              business gave before verifying.
            </p>
          ) : null}
          {can(me, "business.credit_approve") || can(me, "business.quotes") ? (
            <BusinessStatusControls id={b.id} status={b.status} />
          ) : (
            <p className="text-sm text-muted">
              Only account managers and finance change a business’s status.
            </p>
          )}
        </section>
      </div>

      <section aria-labelledby="credit-title" className="stack">
        <h2 id="credit-title" className="text-2xl">
          Credit
        </h2>
        <Figures
          items={[
            { label: "Status", value: humanise(c.status) },
            {
              label: "Limit",
              value: c.limitKobo ? formatKobo(c.limitKobo) : "None",
            },
            { label: "Term", value: c.termDays ? `${c.termDays} days` : "—" },
            { label: "Used", value: formatKobo(c.usedKobo ?? 0) },
            { label: "Available", value: formatKobo(c.availableKobo ?? 0) },
          ]}
        />
        <div className="grid" style={{ ["--grid-min" as string]: "22rem" }}>
          <div className="card stack">
            <h3 className="text-xl">History</h3>
            <Details
              items={[
                [
                  "Asked for",
                  c.requestedLimitKobo
                    ? formatKobo(c.requestedLimitKobo)
                    : undefined,
                ],
                ["Their note", c.applicationNote],
                [
                  "Proposed",
                  c.proposedLimitKobo
                    ? `${formatKobo(c.proposedLimitKobo)} over ${c.proposedTermDays} days`
                    : undefined,
                ],
                [
                  "Proposed by",
                  c.proposedBy
                    ? `${c.proposedBy}, ${formatDateTime(c.proposedAt)}`
                    : undefined,
                ],
                [
                  "Approved by",
                  c.approvedBy
                    ? `${c.approvedBy}, ${formatDateTime(c.approvedAt)}`
                    : undefined,
                ],
                ["Decision note", c.decisionNote],
                [
                  "Hold reason",
                  c.holdReason
                    ? `${c.holdReason}${c.autoHold ? " (automatic)" : ""}`
                    : undefined,
                ],
              ]}
            />
          </div>
          {verified &&
          can(me, "business.credit_request") &&
          ["none", "applied", "declined", "approved"].includes(c.status) &&
          !c.changePending ? (
            <div className="card stack">
              <h3 className="text-xl">
                {c.status === "approved"
                  ? "Propose a new limit"
                  : "Propose a limit"}
              </h3>
              <p className="text-sm text-muted">
                A second person approves it. You can’t approve your own
                proposal.
              </p>
              <ProposeCreditForm
                id={b.id}
                requestedNaira={
                  c.requestedLimitKobo ? c.requestedLimitKobo / 100 : undefined
                }
              />
            </div>
          ) : null}
          {(c.status === "proposed" || c.changePending) &&
          can(me, "business.credit_approve") ? (
            <div className="card stack">
              <h3 className="text-xl">Decide the proposal</h3>
              <CreditDecision id={b.id} />
            </div>
          ) : null}
          {["approved", "on_hold", "suspended"].includes(c.status) &&
          can(me, "business.credit_approve") ? (
            <div className="card stack">
              <h3 className="text-xl">Change the credit line</h3>
              <CreditStatusControls id={b.id} status={c.status} />
            </div>
          ) : null}
        </div>
      </section>

      <section aria-labelledby="members-title" className="stack">
        <h2 id="members-title" className="text-2xl">
          Members
        </h2>
        <Table
          caption="Members"
          rows={b.members ?? []}
          rowKey={(m) => m.userId}
          empty={{
            title: "No members",
            body: "The person who registered is the first admin.",
          }}
          columns={[
            { label: "Name", cell: (m) => `${m.firstName} ${m.lastName}` },
            { label: "Role", cell: (m) => humanise(m.role) },
            { label: "Contact", cell: (m) => m.contact ?? "—" },
            {
              label: "Approval limit",
              numeric: true,
              cell: (m) =>
                m.approvalLimitKobo ? formatKobo(m.approvalLimitKobo) : "—",
            },
            { label: "Joined", cell: (m) => formatDate(m.joinedAt) },
          ]}
        />
      </section>

      <section aria-labelledby="money-title" className="stack">
        <h2 id="money-title" className="text-2xl">
          Money received
        </h2>
        <Table
          caption="Payments and credit notes"
          rows={receipts}
          rowKey={(r) => r.id}
          empty={{
            title: "Nothing received yet",
            body: "Card and transfer payments, deposits, cheques and credit notes appear here.",
          }}
          columns={[
            { label: "Received", cell: (r) => formatDateTime(r.receivedAt) },
            {
              label: "How",
              cell: (r) =>
                humanise(r.source === "manual" ? r.provider : r.source),
            },
            { label: "Reference", cell: (r) => r.providerReference },
            {
              label: "Amount",
              numeric: true,
              cell: (r) => formatKobo(r.amountKobo),
            },
            { label: "Paid", cell: (r) => r.invoices || "—" },
            {
              label: "On account",
              numeric: true,
              cell: (r) =>
                r.onAccountKobo ? formatKobo(r.onAccountKobo) : "—",
            },
          ]}
        />
        {verified && can(me, "business.payments_record") ? (
          <div className="card card--roomy stack">
            <h3 className="text-xl">Record a cheque or bank transfer</h3>
            <RecordPaymentForm id={b.id} today={lagosToday()} />
          </div>
        ) : null}
      </section>
    </div>
  );
}
