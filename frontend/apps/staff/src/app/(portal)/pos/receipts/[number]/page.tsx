import Link from "next/link";
import { notFound } from "next/navigation";
import { connection } from "next/server";

import { ApiError } from "@techshop/api-client";

import { PageHead } from "@/components/PageHead";
import { PrintButton } from "@/features/pos/components/ShiftForms";
import styles from "@/features/pos/components/Receipt.module.css";
import { receipt } from "@/features/pos/server";
import { requireStaff } from "@/features/session/server";
import { formatDateTime, formatKobo } from "@/lib/format";

export const metadata = { title: "Receipt | TechShop Staff" };

export default async function ReceiptPage(
  props: PageProps<"/pos/receipts/[number]">,
) {
  await connection();
  await requireStaff("pos.sell");
  const { number } = await props.params;
  const r = await receipt(number).catch((e) => {
    if (e instanceof ApiError && (e.status === 404 || e.status === 422))
      notFound();
    throw e;
  });
  return (
    <div className="stack stack--lg">
      <PageHead
        title={`Receipt ${r.number}`}
        actions={
          <>
            <PrintButton />
            <Link className="btn btn--inverse btn--sm" href="/pos">
              Next sale
            </Link>
          </>
        }
      />
      <article
        className={`card card--roomy stack ${styles.receipt}`}
        aria-label="Receipt"
      >
        <header className="stack stack--sm">
          <strong>TechShop {r.storeName}</strong>
          <span className="text-sm">{r.storeAddress}</span>
          <span className="text-sm text-muted">
            {r.number} · {formatDateTime(r.soldAt)} · {r.tillLabel} · Served by{" "}
            {r.soldBy}
          </span>
        </header>
        <ul className="stack" style={{ listStyle: "none", padding: 0 }}>
          {(r.lines ?? []).map((l, i) => (
            <li key={`${l.sku}-${l.unit ?? i}`} className="stack stack--sm">
              <div className={styles.row}>
                <span>
                  {l.quantity > 1 ? `${l.quantity} × ` : ""}
                  {l.description}
                </span>
                <span className="tabular-nums">
                  {formatKobo(l.lineTotalKobo)}
                </span>
              </div>
              <span className="text-sm text-muted">
                {l.unit ? `IMEI/serial ${l.unit} · ` : ""}
                {l.warranty}
              </span>
            </li>
          ))}
        </ul>
        <hr className="divider" />
        <div className={`${styles.row} ${styles.total}`}>
          <span>Total</span>
          <span className="tabular-nums">{formatKobo(r.totalKobo)}</span>
        </div>
        <div className={`${styles.row} text-sm text-muted`}>
          <span>Includes VAT</span>
          <span className="tabular-nums">{formatKobo(r.vatKobo)}</span>
        </div>
        {r.tender === "cash" ? (
          <>
            <div className={`${styles.row} text-sm`}>
              <span>Cash</span>
              <span className="tabular-nums">
                {formatKobo(r.tenderedKobo ?? 0)}
              </span>
            </div>
            <div className={`${styles.row} text-sm`}>
              <span>Change</span>
              <span className="tabular-nums">
                {formatKobo(r.changeKobo ?? 0)}
              </span>
            </div>
          </>
        ) : (
          <div className={`${styles.row} text-sm`}>
            <span>Card, slip {r.terminalReference}</span>
            <span className="tabular-nums">{formatKobo(r.totalKobo)}</span>
          </div>
        )}
        <p className="text-sm text-muted">
          Keep this receipt. It is your proof of purchase for warranty claims.
        </p>
      </article>
    </div>
  );
}
