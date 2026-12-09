import Link from "next/link";
import type { CSSProperties } from "react";

import { Breadcrumbs, EmptyState } from "@techshop/ui/components";

import type { MarketCategory } from "@/features/catalogue/mappers";
import { FiltersPanel } from "@/features/catalogue/components/FiltersPanel";
import listing from "@/features/catalogue/components/ProductListing.module.css";
import { ServiceUnavailable } from "@/features/catalogue/components/ServiceUnavailable";
import { SortSelect } from "@/features/catalogue/components/SortSelect";

import { listCars } from "./api";
import { CarCard } from "./components/CarCard";
import styles from "./CarsListing.module.css";
import {
  bodyTypeLabel,
  conditionLabel,
  sortOptions,
  transmissionLabel,
} from "./labels";
import { activeCount, carsHref, type CarQuery } from "./query";

type Props = { category: MarketCategory; query: CarQuery };

const options = (map: Record<string, string>) =>
  Object.entries(map).map(([value, text]) => ({ value, text }));

/**
 * Cars are listings with a viewing flow, not add-to-cart products. Filters are a GET form that
 * writes URL params, so the page works without JavaScript.
 */
export async function CarsListing({ category, query }: Props) {
  const base = `/c/${category.slug}`;
  let page: Awaited<ReturnType<typeof listCars>>;
  try {
    page = await listCars(query);
  } catch {
    return <ServiceUnavailable what="cars" retryHref={carsHref(base, query)} />;
  }
  const cars = page.items ?? [];
  const pages = Math.max(1, Math.ceil(page.total / page.pageSize));
  const active = activeCount(query);

  const select = (
    name: keyof CarQuery,
    legend: string,
    all: string,
    opts: { value: string; text: string }[],
  ) => (
    <fieldset className={listing.group}>
      <legend className={listing.legend}>{legend}</legend>
      <select
        name={name}
        defaultValue={(query[name] as string | undefined) ?? ""}
        className={listing.select}
        aria-label={legend}
      >
        <option value="">{all}</option>
        {opts.map((o) => (
          <option key={o.value} value={o.value}>
            {o.text}
          </option>
        ))}
      </select>
    </fieldset>
  );

  return (
    <main id="main" className="section section--page">
      <div className="container container--wide stack stack--lg">
        <div className="stack stack--sm">
          <Breadcrumbs
            items={[{ label: "Home", href: "/" }, { label: category.name }]}
          />
          <h1 className={styles.title}>{category.name}</h1>
          <p className="text-muted measure">
            {category.description} Every car on sale has checked papers and an
            inspection report. Book a viewing and pay at the dealer.
          </p>
        </div>

        <noscript>
          <style>{`.${listing.filtersBody}{display:flex}.${listing.filtersToggle}{display:none}`}</style>
        </noscript>

        <form
          method="get"
          action={base}
          className="with-sidebar"
          style={
            {
              "--sidebar-width": "15rem",
              "--sidebar-content-min": "65%",
            } as CSSProperties
          }
        >
          <aside aria-label="Filters" className={listing.aside}>
            <FiltersPanel activeCount={active}>
              {select(
                "make",
                "Make",
                "All makes",
                (page.makes ?? []).map((m) => ({
                  value: m.make,
                  text: `${m.make} (${m.cars})`,
                })),
              )}
              {select(
                "condition",
                "Condition",
                "Any condition",
                options(conditionLabel),
              )}
              {select(
                "bodyType",
                "Body type",
                "Any body type",
                options(bodyTypeLabel),
              )}
              {select(
                "transmission",
                "Gearbox",
                "Any gearbox",
                options(transmissionLabel),
              )}
              <fieldset className={listing.group}>
                <legend className={listing.legend}>Price (₦)</legend>
                <div className={listing.priceRow}>
                  <label className={listing.priceField}>
                    <span className="text-xs text-muted">Min</span>
                    <input
                      name="min"
                      inputMode="numeric"
                      autoComplete="off"
                      placeholder="0"
                      defaultValue={query.min ?? ""}
                      className={listing.input}
                    />
                  </label>
                  <label className={listing.priceField}>
                    <span className="text-xs text-muted">Max</span>
                    <input
                      name="max"
                      inputMode="numeric"
                      autoComplete="off"
                      placeholder="Any"
                      defaultValue={query.max ?? ""}
                      className={listing.input}
                    />
                  </label>
                </div>
              </fieldset>
              <div className={listing.filterActions}>
                <button type="submit" className="btn btn--inverse btn--block">
                  Apply filters
                </button>
                {active > 0 ? (
                  <Link href={base} className="btn btn--ghost btn--block">
                    Clear all
                  </Link>
                ) : null}
              </div>
            </FiltersPanel>
          </aside>

          <div className="stack">
            <div className={listing.toolbar}>
              <p className="text-sm text-muted" role="status">
                {page.total === 1 ? "1 car" : `${page.total} cars`}
              </p>
              <SortSelect value={query.sort} options={[...sortOptions]} />
            </div>

            {cars.length ? (
              <ul role="list" className={`grid ${styles.carGrid}`}>
                {cars.map((car) => (
                  <li key={car.slug}>
                    <CarCard car={car} />
                  </li>
                ))}
              </ul>
            ) : (
              <EmptyState
                icon="search"
                title="No cars match"
                action={
                  <Link href={base} className="btn btn--secondary">
                    Clear filters
                  </Link>
                }
              >
                Try a wider price range or another make.
              </EmptyState>
            )}

            {pages > 1 ? (
              <nav aria-label="Pages" className="cluster cluster--between">
                {query.page > 1 ? (
                  <Link
                    href={carsHref(base, { ...query, page: query.page - 1 })}
                    className="btn btn--secondary"
                    rel="prev"
                  >
                    Previous
                  </Link>
                ) : (
                  <span />
                )}
                <span className="text-sm text-muted tabular-nums">
                  Page {query.page} of {pages}
                </span>
                {query.page < pages ? (
                  <Link
                    href={carsHref(base, { ...query, page: query.page + 1 })}
                    className="btn btn--secondary"
                    rel="next"
                  >
                    Next
                  </Link>
                ) : (
                  <span />
                )}
              </nav>
            ) : null}
          </div>
        </form>
      </div>
    </main>
  );
}
