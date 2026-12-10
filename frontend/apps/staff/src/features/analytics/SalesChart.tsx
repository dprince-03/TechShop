import type { Schema } from "@techshop/api-client";

import { formatKobo } from "@/lib/format";

import styles from "./Analytics.module.css";

type Day = Schema<"DaySales">;

const dayLabel = (iso: string) =>
  new Date(`${iso}T12:00:00+01:00`).toLocaleDateString("en-NG", {
    day: "numeric",
    month: "short",
    timeZone: "Africa/Lagos",
  });

/**
 * Daily sales as thin bars on one axis (one series, so no legend; the heading names it).
 * Each bar has a hover title; the table underneath is the accessible and exact view.
 */
export function SalesChart({ days }: { days: Day[] }) {
  const max = Math.max(1, ...days.map((d) => d.salesKobo));
  const ticks = [0, Math.round(days.length / 2), days.length - 1].filter(
    (v, i, a) => a.indexOf(v) === i && days[v],
  );
  return (
    <figure className={styles.chart}>
      <div className={styles.plot} aria-hidden="true">
        <span className={styles.max}>{formatKobo(max)}</span>
        <div className={styles.bars}>
          {days.map((d) => (
            <span
              key={d.day}
              className={styles.barSlot}
              title={`${dayLabel(d.day)}: ${formatKobo(d.salesKobo)} from ${d.orders} order${d.orders === 1 ? "" : "s"}`}
            >
              <span
                className={styles.bar}
                style={{ height: `${(d.salesKobo / max) * 100}%` }}
              />
            </span>
          ))}
        </div>
        <div className={styles.axis}>
          {ticks.map((i) => (
            <span
              key={i}
              style={{ left: `${((i + 0.5) / days.length) * 100}%` }}
            >
              {dayLabel(days[i].day)}
            </span>
          ))}
        </div>
      </div>
      <figcaption>
        <details>
          <summary className="link text-sm">Show as a table</summary>
          <div
            role="region"
            aria-label="Daily sales"
            tabIndex={0}
            className={styles.tableWrap}
          >
            <table className={styles.table}>
              <thead>
                <tr>
                  <th scope="col">Day</th>
                  <th scope="col" className={styles.num}>
                    Orders
                  </th>
                  <th scope="col" className={styles.num}>
                    Sales
                  </th>
                </tr>
              </thead>
              <tbody>
                {days.map((d) => (
                  <tr key={d.day}>
                    <th scope="row">{dayLabel(d.day)}</th>
                    <td className={styles.num}>{d.orders}</td>
                    <td className={styles.num}>{formatKobo(d.salesKobo)}</td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        </details>
      </figcaption>
    </figure>
  );
}
