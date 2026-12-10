import { notFound } from "next/navigation";
import { connection } from "next/server";

import { Status, Table, humanise } from "@techshop/ui/components";
import { sites } from "@techshop/ui/sites";

import { ActionButton } from "@/components/ActionButton";
import { PageHead } from "@/components/PageHead";
import { removeCompatibility } from "@/features/catalogue/actions";
import { FitsForm } from "@/features/catalogue/components/FitsForm";
import { compatibility } from "@/features/catalogue/server";
import { can, requireStaff } from "@/features/session/server";

export const metadata = { title: "Accessories that fit | TechShop Staff" };

const UUID = /^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$/i;

/**
 * The catalogue team's list of accessories that fit a device. Verified pairs show on the
 * product page ("fits your device") and lead the "goes well with" shelf.
 */
export default async function FitsPage(
  props: PageProps<"/catalogue/[id]/fits">,
) {
  await connection();
  const me = await requireStaff("catalog.view");
  const { id } = await props.params;
  if (!UUID.test(id)) notFound();
  const c = await compatibility(id);
  if (!c) notFound();
  const canEdit = can(me, "catalog.edit");
  const pairs = c.pairs ?? [];
  return (
    <div className="stack stack--lg">
      <PageHead
        title={`Accessories that fit ${c.deviceName}`}
        description="Shoppers see verified accessories on the product page, and first on its “goes well with” shelf. Only add what you have checked fits."
        actions={
          <a
            className="btn btn--secondary btn--sm"
            href={`${sites.market}/p/${c.deviceSlug}`}
          >
            View on the market
          </a>
        }
      />
      {canEdit ? <FitsForm deviceId={c.deviceId} /> : null}
      {pairs.length ? (
        <Table
          caption={`Accessories recorded for ${c.deviceName}`}
          rows={pairs}
          rowKey={(p) => p.id}
          columns={[
            { label: "Accessory", cell: (p) => p.accessoryName },
            {
              label: "Status",
              cell: (p) =>
                p.verified ? (
                  <Status label="Verified" tone="success" />
                ) : (
                  <Status label="Not verified" tone="warning" />
                ),
            },
            { label: "Source", cell: (p) => humanise(p.source) },
            {
              label: "Product",
              cell: (p) =>
                p.accessoryStatus === "active" ? (
                  "Active"
                ) : (
                  <Status label={humanise(p.accessoryStatus)} tone="neutral" />
                ),
            },
            ...(canEdit
              ? [
                  {
                    label: "Actions",
                    cell: (p: (typeof pairs)[number]) => (
                      <ActionButton
                        label="Remove"
                        variant="ghost"
                        confirm={`Remove ${p.accessoryName} from this device’s list?`}
                        action={removeCompatibility.bind(
                          null,
                          c.deviceId,
                          p.id,
                        )}
                      />
                    ),
                  },
                ]
              : []),
          ]}
        />
      ) : (
        <p className="text-muted">
          No accessories recorded yet.{" "}
          {canEdit ? "Add the first one above." : ""}
        </p>
      )}
    </div>
  );
}
