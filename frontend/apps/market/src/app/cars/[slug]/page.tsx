import type { Metadata } from "next";
import { notFound } from "next/navigation";
import { connection } from "next/server";

import { Breadcrumbs, CategoryArt, Icon } from "@techshop/ui/components";

import { ServiceUnavailable } from "@/features/catalogue/components/ServiceUnavailable";
import { getCar } from "@/features/cars/api";
import { CarCard } from "@/features/cars/components/CarCard";
import { FinancingForm } from "@/features/cars/components/FinancingForm";
import { ViewingForm } from "@/features/cars/components/ViewingForm";
import {
  bodyTypeLabel,
  conditionLabel,
  documentLabel,
  formatMileage,
  fuelLabel,
  inspectionAreaLabel,
  inspectionResultLabel,
  label,
  price,
  transmissionLabel,
  type CarDetail,
} from "@/features/cars/labels";

import styles from "./car.module.css";

async function load(slug: string): Promise<CarDetail | null | "down"> {
  try {
    return await getCar(slug);
  } catch {
    return "down";
  }
}

export async function generateMetadata(
  props: PageProps<"/cars/[slug]">,
): Promise<Metadata> {
  const car = await load((await props.params).slug);
  return car && car !== "down"
    ? {
        title: `${car.title} | TechShop Cars`,
        description: `${label(conditionLabel, car.condition)}, ${formatMileage(car.mileageKm)}, ${car.location}. ${price(car.priceKobo)}.`,
      }
    : {};
}

const resultIcon = { ok: "check", attention: "wrench", fail: "close" } as const;

export default async function CarPage(props: PageProps<"/cars/[slug]">) {
  await connection();
  const slug = (await props.params).slug;
  const car = await load(slug);
  if (car === "down")
    return <ServiceUnavailable what="this car" retryHref={`/cars/${slug}`} />;
  if (!car) notFound();

  const [cover, ...more] = car.photos ?? [];
  const facts = [
    { label: "Year", value: String(car.year) },
    { label: "Mileage", value: formatMileage(car.mileageKm) },
    { label: "Condition", value: label(conditionLabel, car.condition) },
    { label: "Gearbox", value: label(transmissionLabel, car.transmission) },
    { label: "Fuel", value: label(fuelLabel, car.fuelType) },
    { label: "Body", value: label(bodyTypeLabel, car.bodyType) },
    { label: "Colour", value: car.colour ?? "" },
    { label: "Location", value: car.location },
    { label: "Seller", value: car.sellerName },
    { label: "Listing", value: car.reference },
  ].filter((f) => f.value);
  const papers = car.verifiedDocuments ?? [];
  const inspection = car.inspection;

  return (
    <main id="main" className="section section--page">
      <div className="container container--wide stack stack--lg">
        <Breadcrumbs
          items={[
            { label: "Home", href: "/" },
            { label: "Cars", href: "/c/cars" },
            { label: car.title },
          ]}
        />

        <div className={styles.layout}>
          <div className="stack stack--lg">
            <div className="stack stack--sm">
              <div className="frame frame--wide frame--cover">
                {cover ? (
                  // eslint-disable-next-line @next/next/no-img-element -- asset host not configured for next/image yet
                  <img src={cover.url} alt={cover.alt || car.title} />
                ) : (
                  <CategoryArt category="cars" size="lg" />
                )}
              </div>
              {more.length ? (
                <ul role="list" className={styles.thumbs}>
                  {more.map((p) => (
                    <li key={p.url} className="frame frame--wide frame--cover">
                      {/* eslint-disable-next-line @next/next/no-img-element -- asset host not configured for next/image yet */}
                      <img
                        src={p.url}
                        alt={p.alt || car.title}
                        loading="lazy"
                      />
                    </li>
                  ))}
                </ul>
              ) : null}
            </div>

            <div className="stack stack--sm">
              <div className="cluster">
                <span className="badge">
                  {label(conditionLabel, car.condition)}
                </span>
                {car.inspected ? (
                  <span className="badge badge--accent">
                    <Icon name="check" size={12} />
                    Inspected
                  </span>
                ) : null}
                {car.status !== "active" ? (
                  <span className="badge badge--outline">
                    {car.status === "sold" ? "Sold" : "Reserved"}
                  </span>
                ) : null}
              </div>
              <h1 className={styles.title}>{car.title}</h1>
              <p className={styles.price}>{price(car.priceKobo)}</p>
              <p className="text-sm text-muted">
                Price set by {car.sellerName}. You pay the dealer after viewing
                the car.
              </p>
            </div>

            {car.description ? (
              <section aria-labelledby="about-title">
                <h2 id="about-title" className={styles.sectionTitle}>
                  About this car
                </h2>
                <p className="measure">{car.description}</p>
              </section>
            ) : null}

            <section aria-labelledby="facts-title">
              <h2 id="facts-title" className={styles.sectionTitle}>
                Key facts
              </h2>
              <dl className={styles.facts}>
                {facts.map((f) => (
                  <div key={f.label} className={styles.fact}>
                    <dt className="text-xs text-muted">{f.label}</dt>
                    <dd className={styles.factValue}>{f.value}</dd>
                  </div>
                ))}
              </dl>
            </section>

            <section aria-labelledby="papers-title">
              <h2 id="papers-title" className={styles.sectionTitle}>
                Papers we’ve checked
              </h2>
              {papers.length ? (
                <ul role="list" className={styles.checks}>
                  {papers.map((d) => (
                    <li key={d} className={styles.check}>
                      <Icon
                        name="check"
                        size={18}
                        className={styles.checkIcon}
                      />
                      {label(documentLabel, d)}
                    </li>
                  ))}
                </ul>
              ) : (
                <p className="text-muted">No papers checked yet.</p>
              )}
              <p className="text-xs text-muted">
                A second member of our team checks each paper against the FRSC
                and Customs records. You can see the originals at the viewing.
              </p>
            </section>

            <section aria-labelledby="inspection-title">
              <h2 id="inspection-title" className={styles.sectionTitle}>
                Inspection report
              </h2>
              {inspection ? (
                <>
                  <p className="text-sm text-muted">
                    {inspection.status === "passed_with_notes"
                      ? "Passed, with notes."
                      : "Passed."}{" "}
                    Inspected{" "}
                    {new Date(inspection.inspectedAt).toLocaleDateString(
                      "en-NG",
                      {
                        day: "numeric",
                        month: "long",
                        year: "numeric",
                        timeZone: "Africa/Lagos",
                      },
                    )}
                    .
                  </p>
                  <ul role="list" className={styles.checks}>
                    {(inspection.items ?? []).map((i) => (
                      <li
                        key={i.area}
                        className={styles.check}
                        data-result={i.result}
                      >
                        <Icon
                          name={
                            resultIcon[i.result as keyof typeof resultIcon] ??
                            "wrench"
                          }
                          size={18}
                          className={styles.checkIcon}
                        />
                        <span>
                          <strong>{label(inspectionAreaLabel, i.area)}</strong>:{" "}
                          {label(inspectionResultLabel, i.result)}
                          {i.note ? (
                            <span className="text-muted"> ({i.note})</span>
                          ) : null}
                        </span>
                      </li>
                    ))}
                  </ul>
                </>
              ) : (
                <p className="text-muted">
                  This car hasn’t been inspected yet.
                </p>
              )}
            </section>
          </div>

          <aside className={`${styles.aside} stack stack--lg`}>
            {car.status === "active" ? (
              <>
                <ViewingForm slug={car.slug} carTitle={car.title} />
                <FinancingForm slug={car.slug} />
              </>
            ) : (
              <div className="card card--roomy stack stack--sm" role="status">
                <h2 className={styles.sectionTitle}>
                  {car.status === "sold"
                    ? "This car has been sold"
                    : "This car is reserved"}
                </h2>
                <p className="text-sm text-muted">
                  {car.status === "sold"
                    ? "Have a look at similar cars below."
                    : "A buyer is finishing the purchase. If it falls through, the car goes back on sale."}
                </p>
              </div>
            )}
          </aside>
        </div>

        {car.similar?.length ? (
          <section aria-labelledby="similar-title" className="stack">
            <h2 id="similar-title" className={styles.sectionTitle}>
              Similar cars
            </h2>
            <ul role="list" className={`grid ${styles.similar}`}>
              {car.similar.map((c) => (
                <li key={c.slug}>
                  <CarCard car={c} />
                </li>
              ))}
            </ul>
          </section>
        ) : null}
      </div>
    </main>
  );
}
