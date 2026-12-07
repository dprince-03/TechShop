import Link from "next/link";
import { connection } from "next/server";

import { EmptyState } from "@techshop/ui/components";

import { PageHead } from "@/components/PageHead";
import { NewOrderForm } from "@/features/purchasing/components/NewOrderForm";
import { listSuppliers, listWarehouses } from "@/features/purchasing/server";
import { requireStaff } from "@/features/session/server";

export const metadata = { title: "New purchase order | TechShop Staff" };

export default async function NewPurchaseOrderPage() {
  await connection();
  await requireStaff("purchasing.manage");
  const [suppliers, warehouses] = await Promise.all([
    listSuppliers("active"),
    listWarehouses().catch(() => []),
  ]);
  return (
    <div className="stack stack--lg">
      <PageHead
        title="New purchase order"
        description="Saved as a draft; submit it when it’s right."
      />
      {suppliers.length && warehouses.length ? (
        <NewOrderForm
          suppliers={suppliers.map((s) => ({ id: s.id, name: s.name }))}
          warehouses={warehouses.map((w) => ({ id: w.id, name: w.name }))}
        />
      ) : (
        <EmptyState
          icon="box"
          title={suppliers.length ? "No warehouses" : "No active suppliers"}
        >
          {suppliers.length ? (
            "Add a warehouse in Inventory first."
          ) : (
            <>
              Add one on the{" "}
              <Link className="link" href="/purchasing?tab=suppliers">
                Suppliers
              </Link>{" "}
              tab first.
            </>
          )}
        </EmptyState>
      )}
    </div>
  );
}
