import Link from "next/link";
import { connection } from "next/server";

import { Status, Table } from "@techshop/ui/components";

import { PageHead } from "@/components/PageHead";
import {
  AddTillForm,
  TillStatusButton,
} from "@/features/pos/components/ShiftForms";
import { stores, tills } from "@/features/pos/server";
import { requireStaff } from "@/features/session/server";

export const metadata = { title: "Tills | TechShop Staff" };

export default async function TillsPage() {
  await connection();
  await requireStaff("pos.close_shift");
  const [shops, all] = await Promise.all([stores(), tills()]);
  return (
    <div className="stack stack--lg">
      <PageHead
        title="Tills"
        description="The tills in each store. A till with an open shift can't be retired."
        actions={
          <Link className="btn btn--ghost btn--sm" href="/pos">
            Back to the till
          </Link>
        }
      />
      <Table
        caption="Tills"
        rows={all}
        rowKey={(t) => t.id}
        empty={{ title: "No tills yet", body: "Add the first one below." }}
        columns={[
          { label: "Store", cell: (t) => t.storeName },
          { label: "Till", cell: (t) => t.label },
          {
            label: "Status",
            cell: (t) =>
              t.status === "retired" ? (
                <Status label="Retired" tone="neutral" />
              ) : t.cashierName ? (
                <Status label={`In use: ${t.cashierName}`} tone="info" />
              ) : (
                <Status label="Free" tone="success" />
              ),
          },
          {
            label: "Action",
            cell: (t) =>
              t.shiftId ? null : (
                <TillStatusButton id={t.id} status={t.status} />
              ),
          },
        ]}
      />
      <section className="stack" aria-labelledby="add-till">
        <h2 id="add-till" className="text-xl">
          Add a till
        </h2>
        {shops.length === 0 ? (
          <p className="text-muted">
            No stores yet. A store is set up as a warehouse of the kind “store”.
          </p>
        ) : (
          <AddTillForm
            stores={shops.map((s) => ({ id: s.id, name: s.name }))}
          />
        )}
      </section>
    </div>
  );
}
