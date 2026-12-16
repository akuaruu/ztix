import { Link } from "react-router-dom";
import type { OrderSummary, PartnerOrder } from "../../api/types";
import { formatRemaining } from "../../hooks/useServerClock";
import { formatDateTime, formatRupiah, methodLabel } from "../../lib/format";
import { Modal } from "../ui/Modal";
import { OrderStatusBadge } from "../ui/StatusBadge";
import { statusExplanation } from "./statusCopy";

interface Props {
  order: OrderSummary | PartnerOrder | null;
  audience: "buyer" | "partner";
  /** Waktu server saat ini, untuk sisa waktu bayar. */
  now: number;
  onClose: () => void;
}

const isPartnerOrder = (o: OrderSummary): o is PartnerOrder => "buyerName" in o;

/** Rincian satu transaksi. Dipakai di halaman pembeli dan Event Partner. */
export function TransactionDetailModal({ order, audience, now, onClose }: Props) {
  const remaining = order ? new Date(order.holdExpiresAt).getTime() - now : 0;
  const pending = order?.status === "AWAITING_PAYMENT";

  return (
    <Modal
      open={order !== null}
      onClose={onClose}
      className="tx-modal"
      title={order ? <>Pesanan <span className="mono">{order.code}</span></> : ""}
      closeLabel="Tutup rincian transaksi"
      footer={
        order && audience === "buyer" ? (
          pending && remaining > 0 ? (
            <Link className="btn btn--primary" to={`/orders/${order.id}`}>Lanjutkan pembayaran</Link>
          ) : order.status === "PAID" ? (
            <Link className="btn btn--primary" to="/tickets">Lihat e-ticket</Link>
          ) : (
            <Link className="btn btn--outline" to={`/events/${order.eventId}`}>Lihat event</Link>
          )
        ) : undefined
      }
    >
      {order && (
        <>
          <div className="tx-modal__status" aria-live="polite">
            <OrderStatusBadge status={order.status} />
            {pending && (
              <span className="tx-modal__timer">
                {remaining > 0 ? <>Sisa waktu <strong className="mono">{formatRemaining(remaining)}</strong></> : "Waktu habis, menunggu konfirmasi"}
              </span>
            )}
          </div>
          <p className="tx-modal__explain">{statusExplanation[audience][order.status]}</p>

          <dl className="checkout-modal__details">
            <dt>Event</dt>
            <dd>{order.eventTitle}<br /><span className="muted">{formatDateTime(order.eventStartAt)}</span></dd>
            <dt>Zona</dt>
            <dd>{order.zoneName} · {order.zoneType === "SEATED" ? "Kursi bernomor" : "Zona berdiri"}</dd>
            <dt>{order.seatLabels.length > 0 ? "Kursi" : "Jumlah"}</dt>
            <dd>{order.seatLabels.length > 0 ? order.seatLabels.join(", ") : `${order.quantity} tiket`}</dd>
            {isPartnerOrder(order) && (
              <>
                <dt>Pembeli</dt>
                <dd>{order.buyerName}<br /><span className="muted">{order.buyerEmail}</span></dd>
              </>
            )}
            <dt>Metode</dt>
            <dd>{order.method ? methodLabel[order.method] : "Belum dipilih"}</dd>
            <dt>Dibuat</dt>
            <dd>{formatDateTime(order.createdAt)}</dd>
            {order.paidAt && (
              <>
                <dt>Dibayar</dt>
                <dd>{formatDateTime(order.paidAt)}</dd>
              </>
            )}
          </dl>

          <dl className="summary">
            <dt>Subtotal ({order.quantity} tiket)</dt>
            <dd>{formatRupiah(order.subtotal)}</dd>
            <dt>Biaya layanan</dt>
            <dd>{formatRupiah(order.serviceFee)}</dd>
            <dt className="summary__total">Total</dt>
            <dd className="summary__total">{formatRupiah(order.total)}</dd>
          </dl>
        </>
      )}
    </Modal>
  );
}
