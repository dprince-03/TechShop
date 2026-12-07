import type { Metadata } from "next";
import { connection } from "next/server";

import { Table, humanise } from "@techshop/ui/components";

import { AccountShell } from "@/features/business/components/AccountShell";
import {
  InviteForm,
  InviteRow,
  MemberRow,
} from "@/features/business/components/TeamManager";
import { business, team } from "@/features/business/server";
import { bff } from "@/lib/bff";
import { formatDate, formatKobo } from "@/lib/format";

export const metadata: Metadata = {
  title: "Team | TechShop Wholesale & Retail",
  robots: { index: false },
};

export default async function TeamPage(props: PageProps<"/account/[id]/team">) {
  await connection();
  const { id } = await props.params;
  const session = await bff.requireSession(`/account/${id}/team`);
  const biz = await business(id);
  const t = await team(id);
  const admin = biz.role === "admin";
  return (
    <AccountShell biz={biz} current="/team" title="Team">
      <Table
        caption="Members"
        rows={t.members ?? []}
        rowKey={(m) => m.userId}
        columns={[
          {
            label: "Name",
            cell: (m) => `${m.firstName} ${m.lastName}`.trim() || m.contact,
          },
          { label: "Role", cell: (m) => humanise(m.role) },
          {
            label: "Order limit",
            cell: (m) =>
              m.approvalLimitKobo ? formatKobo(m.approvalLimitKobo) : "None",
            numeric: true,
          },
          { label: "Joined", cell: (m) => formatDate(m.joinedAt) },
          {
            label: "Change",
            cell: (m) => (
              <MemberRow
                businessId={id}
                userId={m.userId}
                role={m.role}
                limitNaira={
                  m.approvalLimitKobo ? m.approvalLimitKobo / 100 : undefined
                }
                isMe={m.userId === session.userId}
                canManage={admin && m.userId !== session.userId}
              />
            ),
          },
        ]}
      />
      {admin ? (
        <>
          <Table
            caption="Invitations"
            rows={t.invites ?? []}
            rowKey={(i) => i.id}
            empty={{
              title: "No open invitations",
              body: "People you invite appear here until they join.",
            }}
            columns={[
              { label: "Sent to", cell: (i) => i.contact },
              { label: "Role", cell: (i) => humanise(i.role) },
              {
                label: "Expires",
                cell: (i) => (i.expired ? "Expired" : formatDate(i.expiresAt)),
              },
              {
                label: "Change",
                cell: (i) => <InviteRow businessId={id} inviteId={i.id} />,
              },
            ]}
          />
          <section className="card card--roomy stack" aria-labelledby="invite">
            <h2 id="invite" className="text-xl">
              Invite a colleague
            </h2>
            <InviteForm businessId={id} />
          </section>
        </>
      ) : null}
    </AccountShell>
  );
}
