import { Link } from "react-router-dom";
import type { OrderSummary } from "../../api/types";
import { formatRemaining } from "../../hooks/useServerClock";
import { formatDateTime, formatRupiah } from "../../lib/format";
import { OrderStatusBadge } from "../ui/StatusBadge";

interface Props {
  order: OrderSummary;
  now: number;
  highlighted: boolean;
  onDetail: () => void;
}

/** Satu baris transaksi pembeli. Order yang menunggu pembayaran menampilkan sisa waktu. */
export function TransactionItem({ order, now, highlighted, onDetail }: Props) {
  const remaining = new Date(order.holdExpiresAt).getTime() - now;
  const pending = order.status === "AWAITING_PAYMENT";
  const urgent = pending && remaining > 0 && remaining <= 120_000;

  return (
    <li className={`tx-item tx-item--${order.status.toLowerCase()}${highlighted ? " is-changed" : ""}`}>
      <div className="tx-item__main">
        <div className="tx-item__head">
          <OrderStatusBadge status={order.status} />
          <span className="tx-item__code mono">{order.code}</span>
        </div>
        <h2 className="tx-item__title">
          <Link to={`/events/${order.eventId}`}>{order.eventTitle}</Link>
        </h2>
        <p className="tx-item__meta">
          {order.zoneName}
          {order.seatLabels.length > 0 ? ` · Kursi ${order.seatLabels.join(", ")}` : ` · ${order.quantity} tiket`}
          {" · "}
          {formatDateTime(order.createdAt)}
        </p>
      </div>

      <div className="tx-item__side">
        <strong className="tx-item__total">{formatRupiah(order.total)}</strong>
        {pending && (
          <span className={`tx-item__timer${urgent ? " is-urgent" : ""}`}>
            {remaining > 0 ? <>Bayar dalam <span className="mono">{formatRemaining(remaining)}</span></> : "Waktu habis"}
          </span>
        )}
        <div className="tx-item__actions">
          {pending && remaining > 0 ? (
            <Link className="btn btn--primary btn--sm" to={`/orders/${order.id}`}>Bayar</Link>
          ) : order.status === "PAID" ? (
            <Link className="btn btn--primary btn--sm" to="/tickets">Lihat tiket</Link>
          ) : null}
          <button type="button" className="btn btn--outline btn--sm" onClick={onDetail}>
            Rincian<span className="visually-hidden"> pesanan {order.code}</span>
          </button>
        </div>
      </div>
    </li>
  );
}
