import { notFound } from "next/navigation";
import { connection } from "next/server";

import { ApiError } from "@techshop/api-client";
import { Status, Table, humanise } from "@techshop/ui/components";
import { sites } from "@techshop/ui/sites";

import { Details } from "@/components/Details";
import { PageHead } from "@/components/PageHead";
import { CarForm } from "@/features/cars/components/CarForm";
import { DocumentForm, PhotoForm } from "@/features/cars/components/CarFiles";
import styles from "@/features/cars/components/Cars.module.css";
import {
  CarStatusControls,
  DocumentControls,
  RemovePhoto,
  ViewingControls,
} from "@/features/cars/components/Controls";
import { InspectionForm } from "@/features/cars/components/InspectionForm";
import {
  AREAS,
  DOCUMENTS,
  SLOTS,
  carStatusTone,
  labelOf,
  viewingTone,
} from "@/features/cars/labels";
import { getCar, listViewings } from "@/features/cars/server";
import { can, requireStaff } from "@/features/session/server";
import { formatDate, formatDateTime, formatKobo } from "@/lib/format";
import { UUID } from "@/lib/actions";

export const metadata = { title: "Car listing | TechShop Staff" };

const RESULT: Record<string, string> = {
  ok: "Good",
  attention: "Needs attention",
  fail: "Failed",
};

export default async function CarPage(props: PageProps<"/cars/[id]">) {
  await connection();
  const me = await requireStaff("cars.view");
  const { id } = await props.params;
  if (!UUID.test(id)) notFound();
  const [car, viewings] = await Promise.all([
    getCar(id).catch((e) => {
      if (e instanceof ApiError && (e.status === 404 || e.status === 422))
        notFound();
      throw e;
    }),
    listViewings(undefined, id),
  ]);
  const manage = can(me, "cars.manage");
  const editable = manage && car.status !== "sold";
  const blockers = car.blockers ?? [];
  const photos = car.photos ?? [];
  const docs = car.documents ?? [];
  const required = car.requiredDocuments ?? [];
  const title = `${car.year} ${car.make} ${car.model}${car.trim ? ` ${car.trim}` : ""}`;

  return (
    <div className="stack stack--lg">
      <PageHead
        title={title}
        description={
          <>
            <Status
              label={humanise(car.status)}
              tone={carStatusTone(car.status)}
            />{" "}
            · {car.reference} · {car.sellerName} · {formatKobo(car.priceKobo)}
          </>
        }
      />

      <div className="grid" style={{ ["--grid-min" as string]: "22rem" }}>
        <section className="card stack" aria-labelledby="state-title">
          <h2 id="state-title" className="text-xl">
            Sale
          </h2>
          {car.status === "draft" || car.status === "withdrawn" ? (
            blockers.length ? (
              <>
                <p className="text-sm">Before it can go on sale:</p>
                <ul className={`text-sm ${styles.blockers}`}>
                  {blockers.map((b) => (
                    <li key={b}>{b}</li>
                  ))}
                </ul>
              </>
            ) : (
              <p className="text-sm">Ready to publish.</p>
            )
          ) : null}
          {manage ? (
            <CarStatusControls
              id={car.id}
              status={car.status}
              ready={blockers.length === 0}
            />
          ) : null}
          {car.status === "active" ||
          car.status === "reserved" ||
          car.status === "sold" ? (
            <a
              className="link link--arrow text-sm"
              href={`${sites.market}/cars/${car.slug}`}
            >
              See the public page
            </a>
          ) : null}
        </section>
        <section className="card stack" aria-label="Details">
          <Details
            items={[
              ["Listed by", car.listedByName],
              [
                "On sale since",
                car.publishedAt ? formatDateTime(car.publishedAt) : undefined,
              ],
              ["Sold", car.soldAt ? formatDateTime(car.soldAt) : undefined],
              ["VIN", car.vin],
              ["Slug", car.slug],
            ]}
          />
        </section>
      </div>

      <section
        className="card card--roomy stack"
        aria-labelledby="photos-title"
      >
        <h2 id="photos-title" className="text-xl">
          Photos ({photos.length})
        </h2>
        {photos.length ? (
          <ul role="list" className={styles.photos}>
            {photos.map((p) => (
              <li key={p.id} className={styles.photo}>
                <div className="frame frame--wide frame--cover">
                  {/* eslint-disable-next-line @next/next/no-img-element -- asset host not configured for next/image yet */}
                  <img src={p.url} alt={p.alt || title} loading="lazy" />
                </div>
                {!p.ready ? (
                  <span className="text-xs text-muted">Still uploading</span>
                ) : null}
                {editable ? (
                  <RemovePhoto carId={car.id} photoId={p.id} />
                ) : null}
              </li>
            ))}
          </ul>
        ) : (
          <p className="text-sm text-muted">No photos yet.</p>
        )}
        {editable ? <PhotoForm carId={car.id} /> : null}
      </section>

      <section
        className="card card--roomy stack"
        aria-labelledby="papers-title"
      >
        <h2 id="papers-title" className="text-xl">
          Papers
        </h2>
        <p className="text-sm text-muted">
          Required for this car:{" "}
          {required.map((k) => labelOf(DOCUMENTS, k)).join(", ")}. Someone other
          than the uploader checks each paper against the FRSC ownership
          platform or the Customs VIN check, then verifies it.
        </p>
        <Table
          caption="Papers on file"
          rows={docs}
          rowKey={(d) => d.id}
          empty={{
            title: "No papers yet",
            body: "Upload the required papers below.",
          }}
          columns={[
            {
              label: "Paper",
              cell: (d) => (
                <a
                  className="link"
                  href={`/cars/${car.id}/documents/${d.fileId}`}
                >
                  {labelOf(DOCUMENTS, d.kind)}
                </a>
              ),
            },
            { label: "Uploaded", cell: (d) => formatDateTime(d.uploadedAt) },
            {
              label: "Status",
              cell: (d) =>
                d.verified ? (
                  <Status
                    label={`Verified by ${d.verifiedByName ?? "staff"}`}
                    tone="success"
                  />
                ) : (
                  <Status label="Waiting for a second check" tone="warning" />
                ),
            },
            ...(editable
              ? [
                  {
                    label: "Action",
                    cell: (d: (typeof docs)[number]) => (
                      <DocumentControls
                        carId={car.id}
                        docId={d.id}
                        verified={d.verified}
                      />
                    ),
                  },
                ]
              : []),
          ]}
        />
        {editable ? (
          <DocumentForm
            carId={car.id}
            required={required.filter((k) => !docs.some((d) => d.kind === k))}
          />
        ) : null}
      </section>

      <section
        className="card card--roomy stack"
        aria-labelledby="inspection-title"
      >
        <h2 id="inspection-title" className="text-xl">
          Inspection
        </h2>
        {car.inspection ? (
          <>
            <p className="text-sm">
              <Status
                label={humanise(car.inspection.status)}
                tone={
                  car.inspection.status === "failed"
                    ? "danger"
                    : car.inspection.status === "passed"
                      ? "success"
                      : "warning"
                }
              />{" "}
              {formatDate(car.inspection.inspectedAt)}
              {car.inspection.inspectorName
                ? ` by ${car.inspection.inspectorName}`
                : ""}
            </p>
            <Details
              items={(car.inspection.items ?? []).map((i) => [
                labelOf(AREAS, i.area),
                `${RESULT[i.result] ?? i.result}${i.note ? `: ${i.note}` : ""}`,
              ])}
            />
          </>
        ) : (
          <p className="text-sm text-muted">Not inspected yet.</p>
        )}
        {editable ? (
          <details>
            <summary className="link">
              {car.inspection
                ? "Record a new inspection"
                : "Record the inspection"}
            </summary>
            <div className="stack" style={{ marginTop: "var(--space-4)" }}>
              <InspectionForm carId={car.id} />
            </div>
          </details>
        ) : null}
      </section>

      <section className="stack" aria-labelledby="viewings-title">
        <h2 id="viewings-title" className="text-xl">
          Viewings
        </h2>
        <Table
          caption="Viewing requests for this car"
          rows={viewings}
          rowKey={(v) => v.id}
          empty={{
            title: "No viewings yet",
            body: "Requests from the car page appear here.",
          }}
          columns={[
            { label: "Ref", cell: (v) => v.reference },
            {
              label: "When",
              cell: (v) => `${formatDate(v.date)}, ${SLOTS[v.slot] ?? v.slot}`,
            },
            { label: "Customer", cell: (v) => `${v.name} · ${v.phone}` },
            {
              label: "Status",
              cell: (v) => (
                <Status
                  label={humanise(v.status)}
                  tone={viewingTone(v.status)}
                />
              ),
            },
            ...(manage
              ? [
                  {
                    label: "Update",
                    cell: (v: (typeof viewings)[number]) => (
                      <ViewingControls id={v.id} status={v.status} />
                    ),
                  },
                ]
              : []),
          ]}
        />
      </section>

      {editable ? (
        <section
          className="card card--roomy stack"
          aria-labelledby="edit-title"
        >
          <h2 id="edit-title" className="text-xl">
            Edit details
          </h2>
          <CarForm car={car} />
        </section>
      ) : null}
    </div>
  );
}
