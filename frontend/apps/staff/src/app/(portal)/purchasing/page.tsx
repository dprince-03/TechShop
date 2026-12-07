import Link from "next/link";
import { connection } from "next/server";

import { Status, Table, humanise } from "@techshop/ui/components";

import { PageHead } from "@/components/PageHead";
import { Tabs } from "@/components/Tabs";
import {
  SupplierForm,
  SupplierStatus,
} from "@/features/purchasing/components/SupplierControls";
import { listOrders, listSuppliers } from "@/features/purchasing/server";
import { poTone } from "@/features/purchasing/status";
import { can, requireStaff } from "@/features/session/server";
import { formatDate, formatKobo, param } from "@/lib/format";

export const metadata = { title: "Purchasing | TechShop Staff" };

const TABS = [
  { key: "orders", label: "Purchase orders" },
  { key: "suppliers", label: "Suppliers" },
];

const FILTERS: [string, string][] = [
  ["", "All"],
  ["draft", "Drafts"],
  ["awaiting_approval", "Waiting approval"],
  ["sent", "Sent"],
  ["partially_received", "Part received"],
  ["received", "Received"],
  ["cancelled", "Cancelled"],
];

export default async function PurchasingPage(props: PageProps<"/purchasing">) {
  await connection();
  const sp = await props.searchParams;
  const tab = TABS.some((t) => t.key === param(sp.tab))
    ? param(sp.tab)!
    : "orders";
  const me = await requireStaff("purchasing.view");
  const manage = can(me, "purchasing.manage");
  return (
    <div className="stack stack--lg">
      <PageHead
        title="Purchasing"
        description="Buying stock from suppliers: purchase orders, approvals and deliveries."
        actions={
          manage ? (
            <Link className="btn btn--inverse btn--sm" href="/purchasing/new">
              New purchase order
            </Link>
          ) : null
        }
      />
      <Tabs
        label="Purchasing sections"
        current={tab}
        items={TABS.map((t) => ({ ...t, href: `/purchasing?tab=${t.key}` }))}
      />
      {tab === "orders" ? (
        <Orders status={param(sp.status) ?? ""} />
      ) : (
        <Suppliers manage={manage} />
      )}
    </div>
  );
}

async function Orders({ status }: { status: string }) {
  const rows = await listOrders(status || undefined);
  return (
    <section className="stack" aria-label="Purchase orders">
      <nav aria-label="Filter" className="cluster">
        {FILTERS.map(([key, label]) => (
          <Link
            key={key}
            href={`/purchasing?tab=orders${key ? `&status=${key}` : ""}`}
            className={`btn btn--sm ${status === key ? "btn--inverse" : "btn--ghost"}`}
            aria-current={status === key ? "true" : undefined}
          >
            {label}
          </Link>
        ))}
      </nav>
      <Table
        caption="Purchase orders, newest first"
        rows={rows}
        rowKey={(o) => o.number}
        href={(o) => `/purchasing/${o.number}`}
        empty={{
          title: "No purchase orders",
          body: "Raise one with “New purchase order”.",
        }}
        columns={[
          { label: "PO", cell: (o) => o.number },
          { label: "Supplier", cell: (o) => o.supplierName },
          { label: "Deliver to", cell: (o) => o.warehouseName },
          {
            label: "Status",
            cell: (o) => (
              <Status label={humanise(o.status)} tone={poTone(o.status)} />
            ),
          },
          {
            label: "Total",
            numeric: true,
            cell: (o) => formatKobo(o.totalKobo),
          },
          { label: "Raised", cell: (o) => formatDate(o.createdAt) },
        ]}
      />
    </section>
  );
}

async function Suppliers({ manage }: { manage: boolean }) {
  const rows = await listSuppliers();
  return (
    <section className="stack" aria-label="Suppliers">
      <Table
        caption="Suppliers"
        rows={rows}
        rowKey={(s) => s.id}
        empty={{
          title: "No suppliers yet",
          body: "Add the companies TechShop buys stock from.",
        }}
        columns={[
          { label: "Supplier", cell: (s) => s.name },
          { label: "RC number", cell: (s) => s.rcNumber ?? "—" },
          {
            label: "Contact",
            cell: (s) =>
              [s.contactName, s.phone, s.email].filter(Boolean).join(" · ") ||
              "—",
          },
          {
            label: "Status",
            cell: (s) => (
              <Status
                label={humanise(s.status)}
                tone={
                  s.status === "active"
                    ? "success"
                    : s.status === "on_hold"
                      ? "warning"
                      : "neutral"
                }
              />
            ),
          },
          ...(manage
            ? [
                {
                  label: "Change",
                  cell: (s: (typeof rows)[number]) => (
                    <SupplierStatus id={s.id} status={s.status} />
                  ),
                },
              ]
            : []),
        ]}
      />
      {manage ? (
        <div className="card card--roomy stack">
          <h2 className="text-xl">Add a supplier</h2>
          <SupplierForm />
        </div>
      ) : null}
    </section>
  );
}
