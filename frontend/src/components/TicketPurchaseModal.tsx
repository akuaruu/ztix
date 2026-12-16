import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import { useNavigate } from "react-router-dom";
import { api, ApiError } from "../api/client";
import type { EventSummary, Seat, Zone } from "../api/types";
import { formatRupiah } from "../lib/format";
import { useSession } from "../lib/session";
import { CheckIcon, ClockIcon, CloseIcon, InfoIcon, TicketIcon } from "./Icons";
import { SeatMap } from "./SeatMap";
import { Dialog } from "./ui/Dialog";

/** Kunci acak 32 karakter hex, cocok dengan pola Idempotency-Key di server. */
function newIdempotencyKey(): string {
  const b = new Uint8Array(16);
  crypto.getRandomValues(b);
  return Array.from(b, (x) => x.toString(16).padStart(2, "0")).join("");
}

interface TicketPurchaseModalProps {
  open: boolean;
  event: EventSummary;
  zone: Zone | null;
  onClose: () => void;
}

/**
 * Popup modal beli tiket 2 tahap (mengikuti Referensi/EventDetail + PRD FR-07, FR-08):
 * Tahap 1: Informasi tiket & pilih kursi/jumlah.
 * Tahap 2: Konfirmasi data persiapan sebelum kursi/kuota ditahan dan lanjut ke checkout.
 */
export function TicketPurchaseModal({ open, event, zone, onClose }: TicketPurchaseModalProps) {
  const nav = useNavigate();
  const { user } = useSession();

  const [step, setStep] = useState<1 | 2>(1);
  const [seats, setSeats] = useState<Seat[]>([]);
  const [loadingSeats, setLoadingSeats] = useState(false);
  const [selected, setSelected] = useState<string[]>([]);
  const [qty, setQty] = useState(1);
  const [confirmedPrep, setConfirmedPrep] = useState(false);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const idem = useRef<{ sig: string; key: string } | null>(null);

  const loadSeats = useCallback(async (zoneId: string) => {
    setLoadingSeats(true);
    setError("");
    try {
      const list = await api.seats(zoneId);
      setSeats(list);
    } catch {
      setError("Gagal memuat peta kursi. Coba muat ulang.");
    } finally {
      setLoadingSeats(false);
    }
  }, []);

  // Setiap kali modal dibuka untuk sebuah zona, mulai lagi dari tahap 1.
  useEffect(() => {
    if (!open || !zone) return;
    setStep(1);
    setSelected([]);
    setQty(1);
    setConfirmedPrep(false);
    setError("");
    setSeats([]);
    if (zone.type === "SEATED") loadSeats(zone.id);
  }, [open, zone, loadSeats]);

  const max = event.maxTicketsPerOrder;
  const maxStanding = zone?.type === "STANDING" ? Math.max(1, Math.min(max, zone.remainingQuota ?? max)) : max;

  const selectedSeats = useMemo(
    () =>
      selected
        .map((sid) => seats.find((s) => s.id === sid))
        .filter((s): s is Seat => Boolean(s)),
    [selected, seats],
  );

  const subtotal = useMemo(() => {
    if (!zone) return 0;
    if (zone.type === "SEATED") {
      return selectedSeats.reduce(
        (sum, s) => sum + (s.class === "VIP" ? zone.priceVip ?? 0 : zone.priceRegular ?? 0),
        0,
      );
    }
    return qty * (zone.price ?? 0);
  }, [zone, selectedSeats, qty]);

  const toggleSeat = (seatId: string) => {
    setError("");
    setSelected((cur) =>
      cur.includes(seatId) ? cur.filter((x) => x !== seatId) : cur.length < max ? [...cur, seatId] : cur,
    );
  };

  const canProceedStep1 =
    Boolean(zone) &&
    (zone?.type === "SEATED"
      ? selected.length > 0 && !loadingSeats
      : qty > 0 && (zone?.remainingQuota ?? 0) >= qty);

  const handleClose = () => {
    if (busy) return;
    onClose();
  };

  const submitOrder = async () => {
    if (!zone) return;
    if (!user) {
      onClose();
      nav(`/auth?o=login&next=${encodeURIComponent(`/events/${event.id}`)}`);
      return;
    }
    if (user.role !== "BUYER") {
      setError("Gunakan akun pembeli untuk memesan tiket.");
      return;
    }
    setBusy(true);
    setError("");
    try {
      const sel = zone.type === "SEATED" ? { seatIds: selected } : { quantity: qty };
      // Kunci yang sama dipakai ulang selama pilihan tidak berubah, sehingga
      // percobaan ulang setelah koneksi putus mendapat order yang sudah ada.
      const sig = `${zone.id}|${zone.type === "SEATED" ? [...selected].sort().join(",") : `q${qty}`}`;
      if (idem.current?.sig !== sig) idem.current = { sig, key: newIdempotencyKey() };
      const order = await api.createOrder(zone.id, sel, idem.current.key);
      idem.current = null;
      onClose();
      nav(`/orders/${order.id}`);
    } catch (e) {
      if (e instanceof ApiError && e.body.error === "SEAT_UNAVAILABLE") {
        setError("Sebagian kursi baru saja diambil pembeli lain. Peta sudah diperbarui, silakan pilih ulang.");
        setSelected((cur) => cur.filter((s) => !(e.body.unavailableSeats ?? []).includes(s)));
        loadSeats(zone.id);
      } else {
        setError(e instanceof ApiError ? e.body.message : "Gagal membuat pesanan.");
      }
    } finally {
      setBusy(false);
    }
  };

  if (!zone) return null;

  const isFreeZone =
    zone.type === "STANDING" ? (zone.price ?? 0) === 0 : (zone.priceRegular ?? 0) === 0 && (zone.priceVip ?? 0) === 0;
  const ticketCount = zone.type === "SEATED" ? selected.length : qty;

  return (
    <Dialog
      open={open}
      onClose={handleClose}
      dismissible={!busy}
      className="ticket-modal"
      aria-labelledby="ticket-modal-title"
    >
      <div className="ticket-modal__shell">
        <header className="ticket-modal__header">
          <div>
            <p className="eyebrow">Pemesanan Tiket</p>
            <h2 id="ticket-modal-title">Beli Tiket</h2>
          </div>
          <button
            type="button"
            className="checkout-modal__close"
            aria-label="Tutup modal beli tiket"
            onClick={handleClose}
            disabled={busy}
          >
            <CloseIcon width={18} height={18} />
          </button>
        </header>

        <nav className="modal-stepper" aria-label="Tahapan pemesanan">
          <ol className="modal-stepper__list">
            <li className={`modal-stepper__item${step === 1 ? " is-current" : " is-done"}`}>
              <span className="modal-stepper__badge" aria-hidden="true">
                {step > 1 ? <CheckIcon width={14} height={14} /> : "1"}
              </span>
              <span className="modal-stepper__label">Informasi &amp; Pilih Tiket</span>
            </li>
            <li className="modal-stepper__line" aria-hidden="true" />
            <li className={`modal-stepper__item${step === 2 ? " is-current" : ""}`}>
              <span className="modal-stepper__badge" aria-hidden="true">2</span>
              <span className="modal-stepper__label">Data Persiapan</span>
            </li>
          </ol>
        </nav>

        <div className="ticket-modal__body">
          {step === 1 ? (
            <div className="ticket-modal__step">
              <div className="ticket-modal__offer">
                <div>
                  <p className="ticket-modal__event-name">{event.title}</p>
                  <p className="ticket-modal__zone-meta">
                    Zona <strong>{zone.name}</strong> · {zone.type === "SEATED" ? "Kursi bernomor" : "Zona berdiri"}
                  </p>
                </div>
                <div className="ticket-modal__zone-price">
                  {zone.type === "SEATED" ? (
                    <>
                      <span>Reguler {zone.priceRegular === 0 ? "Gratis" : formatRupiah(zone.priceRegular ?? 0)}</span>
                      {Boolean(zone.priceVip) && (
                        <span className="muted">VIP {formatRupiah(zone.priceVip ?? 0)}</span>
                      )}
                    </>
                  ) : (
                    <span>{zone.price === 0 ? "Gratis" : formatRupiah(zone.price ?? 0)}</span>
                  )}
                </div>
              </div>

              <div className="ticket-modal__rules">
                <h3>Ketentuan Tiket {zone.name}</h3>
                <ul>
                  <li>
                    <TicketIcon width={18} height={18} />
                    <div>
                      <strong>Batas Maksimum Pembelian</strong>
                      <p>Maksimal pembelian {max} tiket dalam satu transaksi. Satu pesanan berlaku untuk satu zona.</p>
                    </div>
                  </li>
                  <li>
                    <ClockIcon width={18} height={18} />
                    <div>
                      <strong>Waktu Penahanan Tiket</strong>
                      <p>
                        Setelah menekan Beli Tiket, {zone.type === "SEATED" ? "kursimu" : "kuotamu"} ditahan selama{" "}
                        {event.holdMinutes} menit untuk menyelesaikan pembayaran.
                      </p>
                    </div>
                  </li>
                </ul>
              </div>

              {zone.type === "SEATED" ? (
                <div className="ticket-modal__selector">
                  <div className="ticket-modal__selector-head">
                    <h3>Pilih Kursi</h3>
                    <span className="muted">Klik kursi tersedia pada peta di bawah</span>
                  </div>
                  {loadingSeats ? (
                    <p className="muted">Memuat peta kursi…</p>
                  ) : (
                    <SeatMap zone={zone} seats={seats} selected={selected} max={max} onToggle={toggleSeat} />
                  )}
                  {selectedSeats.length > 0 && (
                    <div className="selected-seats" aria-label="Kursi yang dipilih">
                      <span className="selected-seats__label">Kursi dipilih:</span>
                      <div className="selected-seats__chips">
                        {selectedSeats.map((s) => (
                          <button
                            key={s.id}
                            type="button"
                            className="seat-chip"
                            onClick={() => toggleSeat(s.id)}
                            aria-label={`Hapus kursi ${s.rowLabel}${s.number}`}
                          >
                            <span>
                              {s.rowLabel}
                              {s.number} ({s.class === "VIP" ? "VIP" : "Reguler"})
                            </span>
                            <span aria-hidden="true">×</span>
                          </button>
                        ))}
                      </div>
                    </div>
                  )}
                </div>
              ) : (
                <div className="ticket-modal__selector">
                  <div className="ticket-modal__standing-row">
                    <div>
                      <h3>Jumlah Tiket</h3>
                      <p className="muted">
                        Sisa kuota {zone.remainingQuota ?? 0} tiket · maksimal {max} tiket per order
                      </p>
                    </div>
                    <div className="stepper">
                      <button
                        type="button"
                        onClick={() => setQty((q) => Math.max(1, q - 1))}
                        disabled={qty <= 1}
                        aria-label="Kurangi jumlah tiket"
                      >
                        −
                      </button>
                      <output aria-live="polite">{qty}</output>
                      <button
                        type="button"
                        onClick={() => setQty((q) => Math.min(maxStanding, q + 1))}
                        disabled={qty >= maxStanding}
                        aria-label="Tambah jumlah tiket"
                      >
                        +
                      </button>
                    </div>
                  </div>
                </div>
              )}

              {error && (
                <p className="alert" role="alert">
                  {error}
                </p>
              )}
            </div>
          ) : (
            <div className="ticket-modal__step">
              <div className="ticket-modal__offer">
                <div>
                  <p className="ticket-modal__event-name">{event.title}</p>
                  <p className="ticket-modal__zone-meta">
                    Zona <strong>{zone.name}</strong> ·{" "}
                    {zone.type === "SEATED"
                      ? `${selectedSeats.length} kursi (${selectedSeats.map((s) => `${s.rowLabel}${s.number}`).join(", ")})`
                      : `${qty} tiket`}
                  </p>
                </div>
                <div className="ticket-modal__zone-price">
                  <strong>{isFreeZone && subtotal === 0 ? "Gratis" : formatRupiah(subtotal)}</strong>
                  {!isFreeZone && <span className="muted">+ biaya layanan</span>}
                </div>
              </div>

              <div className="prep-card">
                <div className="prep-card__head">
                  <InfoIcon width={20} height={20} />
                  <h3>Data yang Perlu Disiapkan</h3>
                </div>
                <p className="muted">
                  Sebelum melanjutkan ke halaman checkout, pastikan kamu sudah menyiapkan data-data berikut:
                </p>
                <div className="prep-card__box">
                  <h4>Data Pemesan</h4>
                  <ul>
                    <li>
                      <CheckIcon width={16} height={16} />
                      <span>
                        <strong>Nama Lengkap</strong> sesuai KTP atau identitas resmi
                      </span>
                    </li>
                    <li>
                      <CheckIcon width={16} height={16} />
                      <span>
                        <strong>Email yang aktif</strong> untuk menerima e-ticket QR
                      </span>
                    </li>
                    <li>
                      <CheckIcon width={16} height={16} />
                      <span>
                        <strong>Nomor WhatsApp yang aktif</strong> untuk notifikasi pesanan
                      </span>
                    </li>
                  </ul>
                </div>
              </div>

              <label className="prep-confirm">
                <input
                  type="checkbox"
                  checked={confirmedPrep}
                  onChange={(e) => setConfirmedPrep(e.target.checked)}
                />
                <span>
                  <strong>Saya sudah memahami dan menyiapkan data yang diperlukan</strong>
                  <small>
                    Dengan mencentang ini, kamu siap mengisi formulir checkout dan menyelesaikan pembayaran dalam{" "}
                    {event.holdMinutes} menit setelah tiket ditahan.
                  </small>
                </span>
              </label>

              {!user && (
                <p className="notice" role="status">
                  Kamu belum masuk akun. Setelah menekan <strong>Beli Tiket</strong>, kamu akan diarahkan ke halaman masuk
                  pembeli terlebih dahulu.
                </p>
              )}

              {error && (
                <div className="alert ticket-modal__alert" role="alert">
                  <p>{error}</p>
                  {zone.type === "SEATED" && (
                    <button
                      type="button"
                      className="btn btn--outline btn--sm"
                      onClick={() => {
                        setError("");
                        setStep(1);
                      }}
                    >
                      Pilih ulang kursi
                    </button>
                  )}
                </div>
              )}
            </div>
          )}
        </div>

        <footer className="ticket-modal__footer">
          {step === 1 ? (
            <>
              <div className="ticket-modal__total">
                <span>
                  {ticketCount > 0
                    ? `${ticketCount} tiket dipilih`
                    : zone.type === "SEATED"
                      ? "Belum ada kursi dipilih"
                      : "Pilih jumlah tiket"}
                </span>
                <strong>
                  {isFreeZone && subtotal === 0 ? "Gratis" : formatRupiah(subtotal)}
                  {!isFreeZone && ticketCount > 0 && <small> + biaya layanan</small>}
                </strong>
              </div>
              <div className="ticket-modal__actions">
                <button type="button" className="btn btn--outline" onClick={handleClose}>
                  Batal
                </button>
                <button
                  type="button"
                  className="btn btn--primary"
                  disabled={!canProceedStep1}
                  onClick={() => {
                    setError("");
                    setStep(2);
                  }}
                >
                  Lanjutkan
                </button>
              </div>
            </>
          ) : (
            <>
              <button
                type="button"
                className="btn btn--outline"
                onClick={() => {
                  setError("");
                  setStep(1);
                }}
                disabled={busy}
              >
                Kembali
              </button>
              <button
                type="button"
                className="btn btn--primary"
                disabled={!confirmedPrep || busy}
                onClick={submitOrder}
              >
                {busy ? "Menahan tiket…" : "Beli Tiket"}
              </button>
            </>
          )}
        </footer>
      </div>
    </Dialog>
  );
}
