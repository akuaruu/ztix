import QRCode from "qrcode";
import { useEffect, useState } from "react";
import { Link } from "react-router-dom";
import { api } from "../../api/client";
import type { EventSummary, Ticket } from "../../api/types";
import { EmptyState, SkeletonRows } from "../../components/ui/States";
import { formatDateTime } from "../../lib/format";

// ---------- Tiket saya (FR-13, UC-11) ----------

function TicketQR({ token }: { token: string }) {
  const [src, setSrc] = useState("");
  useEffect(() => {
    QRCode.toDataURL(token, { margin: 1, width: 220, errorCorrectionLevel: "M" }).then(setSrc);
  }, [token]);
  return src ? <img className="qr" src={src} alt="QR e-ticket. Tunjukkan ke petugas, jangan dibagikan." /> : null;
}

const ticketStatusLabel: Record<Ticket["status"], string> = {
  ACTIVE: "Aktif",
  USED: "Sudah dipakai",
  CANCELLED: "Dibatalkan",
};

export function MyTicketsPage() {
  const [tickets, setTickets] = useState<Ticket[] | null>(null);
  const [eventMap, setEventMap] = useState<Record<string, EventSummary>>({});

  useEffect(() => {
    api.myTickets().then(setTickets).catch(() => setTickets([]));
    api
      .events()
      .then((list) => setEventMap(Object.fromEntries(list.map((ev) => [ev.id, ev]))))
      .catch(() => {});
  }, []);

  if (!tickets) return <SkeletonRows label="Memuat tiket" />;
  if (tickets.length === 0) {
    return (
      <EmptyState
        title="Belum ada e-ticket"
        action={<Link to="/events" className="btn btn--primary">Jelajah event</Link>}
      >
        E-ticket ber-QR muncul di sini setelah pembayaran diterima. Pesanan yang belum dibayar ada di tab Transaksi.
      </EmptyState>
    );
  }

  return (
    <section aria-label="Daftar e-ticket" className="buyer-hub__panel">
      <p className="notice">Jangan bagikan QR e-ticket ke siapa pun. Satu QR hanya berlaku untuk satu kali masuk.</p>
      <ul className="ticket-list">
        {tickets.map((t) => {
          const ev = eventMap[t.eventId];
          return (
            <li key={t.id} className={`ticket ticket--${t.status.toLowerCase()}`}>
              <div className="ticket__info">
                <div className="ticket__head">
                  <span className={`pill ticket-status ticket-status--${t.status.toLowerCase()}`}>{ticketStatusLabel[t.status]}</span>
                  {ev && <Link to={`/events/${ev.id}`} className="ticket__event-link">{ev.title}</Link>}
                </div>
                <strong>{t.zoneName}{t.seatLabel && ` · Kursi ${t.seatLabel}`}</strong>
                <p className="muted">
                  {t.status === "USED" && t.checkedInAt ? `Check-in pada ${formatDateTime(t.checkedInAt)}` : `Terbit ${formatDateTime(t.issuedAt)}`}
                </p>
              </div>
              {t.status === "ACTIVE" && <TicketQR token={t.qrToken} />}
              {import.meta.env.DEV && t.status === "ACTIVE" && (
                <p className="dev-token">
                  Mode development, untuk uji check-in manual:<br />
                  event <code>{t.eventId}</code><br />
                  kode <code>{t.qrToken}</code>
                </p>
              )}
            </li>
          );
        })}
      </ul>
    </section>
  );
}
