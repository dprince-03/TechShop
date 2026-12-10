import type { CSSProperties } from "react";
import Link from "next/link";

import { CategoryArt, Icon } from "@techshop/ui/components";

import {
  conditionLabel,
  formatMileage,
  label,
  price,
  transmissionLabel,
  type CarCard as Car,
} from "../labels";

import styles from "./CarCard.module.css";

/** Car listing card. Cars lead to a viewing request, never add-to-cart. */
export function CarCard({ car }: { car: Car }) {
  const reserved = car.status === "reserved";
  return (
    <article className={`card card--interactive ${styles.car}`}>
      <div className="frame frame--wide frame--cover">
        {car.coverUrl ? (
          // eslint-disable-next-line @next/next/no-img-element -- asset host not configured for next/image yet
          <img src={car.coverUrl} alt="" loading="lazy" />
        ) : (
          <CategoryArt category="cars" />
        )}
      </div>
      <div
        className="cluster"
        style={{ "--cluster-gap": "var(--space-1)" } as CSSProperties}
      >
        <span className="badge">{label(conditionLabel, car.condition)}</span>
        {car.inspected ? (
          <span className="badge badge--accent">
            <Icon name="check" size={12} />
            Inspected
          </span>
        ) : null}
        {reserved ? (
          <span className="badge badge--outline">Reserved</span>
        ) : null}
      </div>
      <h3 className={styles.title}>
        <Link href={`/cars/${car.slug}`} className={styles.stretched}>
          {car.title}
        </Link>
      </h3>
      <p className="text-xs text-muted tabular-nums">
        {formatMileage(car.mileageKm)} ·{" "}
        {label(transmissionLabel, car.transmission)}
      </p>
      <p className={`text-xs text-muted ${styles.location}`}>
        <Icon name="pin" size={14} />
        {car.location}
      </p>
      <p className={styles.price}>{price(car.priceKobo)}</p>
      <span className="link link--arrow text-sm">
        {reserved ? "See details" : "Book a viewing"}
      </span>
    </article>
  );
}
