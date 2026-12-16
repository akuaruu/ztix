import { useEffect, useMemo, useState } from "react";
import { Link, useParams } from "react-router-dom";
import { api } from "../../api/client";
import type { EventSummary, Zone } from "../../api/types";
import {
  CalendarIcon,
  CheckIcon,
  ClockIcon,
  CopyIcon,
  InstagramIcon,
  MapIcon,
  NotesIcon,
  PinIcon,
  ShareIcon,
  TicketIcon,
} from "../../components/Icons";
import { TicketPurchaseModal } from "../../components/TicketPurchaseModal";
import { Modal } from "../../components/ui/Modal";
import {
  formatDayMonth,
  formatEventDateHeading,
  formatEventTime,
  formatShortDate,
  isSalesClosed,
  isSalesStarted,
  resolveCategory,
} from "../../lib/eventUi";
import { formatDateTime, formatRupiah } from "../../lib/format";

type DetailTab = "tnc" | "ticket" | "venue";

function initials(name: string) {
  const parts = name.trim().split(/\s+/).filter(Boolean);
  return parts.slice(0, 2).map((p) => p[0]).join("").toUpperCase() || "ZT";
}

function buildDynamicDescription(event: EventSummary, zones: Zone[]): string {
  if (event.description && event.description.trim()) return event.description.trim();
  const zoneNames = zones.map((z) => z.name).join(", ");
  const hasSeated = zones.some((z) => z.type === "SEATED");
  const hasStanding = zones.some((z) => z.type === "STANDING");
  const zoneSummary =
    zones.length === 0
      ? "Zona tiket sedang disiapkan oleh penyelenggara."
      : hasSeated && hasStanding
        ? `Tersedia pilihan zona kursi bernomor dan zona berdiri (${zoneNames}).`
        : hasSeated
          ? `Tersedia pilihan zona kursi bernomor (${zoneNames}) yang dapat dipilih langsung dari peta kursi.`
          : `Tersedia pilihan zona berdiri berbasis kuota (${zoneNames}).`;

  return `${event.title} akan diselenggarakan pada ${formatEventDateHeading(event.startAt)} pukul ${formatEventTime(event.startAt)} bertempat di ${event.venueName}. ${zoneSummary} Setiap pesanan dapat membeli maksimal ${event.maxTicketsPerOrder} tiket dalam satu zona, dan tiketmu ditahan selama ${event.holdMinutes} menit selama proses pembayaran berlangsung. E-ticket ber-QR terbit otomatis setelah pembayaran diterima.`;
}

/** Halaman Detail Event dinamis (FR-06, FR-07) sesuai data Event Partner + modal Beli Tiket 2 tahap. */
export function EventPage() {
  const { id = "" } = useParams();

  const [event, setEvent] = useState<EventSummary | null>(null);
  const [zones, setZones] = useState<Zone[]>([]);
  const [error, setError] = useState("");
  const [activeTab, setActiveTab] = useState<DetailTab>("ticket");
  const [descExpanded, setDescExpanded] = useState(false);
  const [modalZone, setModalZone] = useState<Zone | null>(null);
  const [shareOpen, setShareOpen] = useState(false);
  const [copied, setCopied] = useState(false);

  useEffect(() => {
    setEvent(null);
    setZones([]);
    setError("");
    setModalZone(null);
    setDescExpanded(false);
    setActiveTab("ticket");
    api
      .event(id)
      .then((r) => {
        setEvent(r.event);
        setZones(r.zones);
      })
      .catch(() => setError("Event tidak ditemukan atau belum dipublikasikan."));
  }, [id]);

  const category = useMemo(() => (event ? resolveCategory(event) : null), [event]);
  const description = useMemo(() => (event ? buildDynamicDescription(event, zones) : ""), [event, zones]);

  if (!event) {
    return (
      <main className="page page--wide">
        {error ? (
          <div className="empty">
            <p>{error}</p>
            <Link to="/events" className="btn btn--outline">
              Kembali ke daftar event
            </Link>
          </div>
        ) : (
          <p className="muted">Memuat detail event…</p>
        )}
      </main>
    );
  }

  const now = Date.now();
  const salesClosed = isSalesClosed(event, now);
  const salesStarted = isSalesStarted(event, now);
  const onSale = salesStarted && !salesClosed;
  const organizerLabel = event.organizerName?.trim() || "Penyelenggara Terverifikasi";
  const { day, month } = formatDayMonth(event.startAt);
  const canExpandDesc = description.length > 240;
  const shareUrl = typeof window !== "undefined" ? window.location.href : "";
  const shareText = `${event.title} di ${event.venueName}`;
  const seatedZones = zones.filter((z) => z.type === "SEATED");

  const copyShareUrl = async () => {
    try {
      await navigator.clipboard.writeText(shareUrl);
      setCopied(true);
      setTimeout(() => setCopied(false), 2000);
    } catch {
      setCopied(false);
    }
  };

  return (
    <main className="page page--wide event-detail-page">
      <nav className="breadcrumb" aria-label="Navigasi halaman">
        <Link to="/">Beranda</Link>
        <span aria-hidden="true">/</span>
        <Link to="/events">Event</Link>
        <span aria-hidden="true">/</span>
        <span aria-current="page">{event.title}</span>
      </nav>

      <article className="event-detail-card">
        <div className="event-detail-banner">
          {event.imageUrl ? (
            <img src={event.imageUrl} alt={`Banner ${event.title}`} />
          ) : (
            <div className="event-detail-banner__placeholder">
              <div className="event-detail-banner__date" aria-hidden="true">
                <strong>{day}</strong>
                <span>{month}</span>
              </div>
              <div className="event-detail-banner__copy">
                <span className="pill">{category ? category.label : "Event ZTix"}</span>
                <p>{event.venueName}</p>
              </div>
              <TicketIcon width={48} height={48} className="event-detail-banner__icon" />
            </div>
          )}
          <span
            className={`event-detail-status ${
              salesClosed ? "is-closed" : !salesStarted ? "is-upcoming" : "is-open"
            }`}
          >
            {salesClosed ? "Penjualan ditutup" : !salesStarted ? "Segera dibuka" : "Penjualan dibuka"}
          </span>
        </div>

        <div className="event-detail-head">
          <time className="event-detail-time" dateTime={event.startAt}>
            <CalendarIcon width={18} height={18} />
            <span>
              <strong>{formatEventDateHeading(event.startAt)}</strong> • {formatEventTime(event.startAt)}
              {event.endAt ? ` – ${formatEventTime(event.endAt)}` : ""}
            </span>
          </time>

          <h1>{event.title}</h1>

          {category && (
            <Link className="event-detail-cat" to={`/events?category=${category.slug}`}>
              {category.label}
            </Link>
          )}
        </div>

        <div className="event-detail-body">
          <div className="event-organizer-bar">
            <div className="event-organizer-bar__info">
              <span className="avatar" aria-hidden="true">
                {initials(organizerLabel)}
              </span>
              <div>
                <span className="event-organizer-bar__label">Diselenggarakan oleh</span>
                <p className="event-organizer-bar__name">{organizerLabel}</p>
              </div>
            </div>

            <div className="event-organizer-bar__actions">
              {event.organizerInstagram && (
                <a
                  className="pill-action"
                  href={
                    event.organizerInstagram.startsWith("http")
                      ? event.organizerInstagram
                      : `https://instagram.com/${event.organizerInstagram.replace(/^@/, "")}`
                  }
                  target="_blank"
                  rel="noopener noreferrer"
                >
                  <InstagramIcon width={16} height={16} />
                  <span>{event.organizerInstagram.replace(/^https?:\/\/(www\.)?instagram\.com\//, "@").replace(/\/$/, "")}</span>
                </a>
              )}
              <button
                type="button"
                className="pill-action"
                onClick={() => setShareOpen(true)}
                aria-label="Bagikan event"
              >
                <ShareIcon width={16} height={16} />
                <span>Bagikan</span>
              </button>
            </div>
          </div>

          <div className="event-detail-facts">
            <p className="meta">
              <PinIcon />
              <span>{event.venueName}</span>
            </p>
            <ul className="event-fact-chips" aria-label="Ketentuan ringkas event">
              <li>
                <CalendarIcon width={15} height={15} />
                <span>
                  Penjualan {formatShortDate(event.salesStart)} – {formatShortDate(event.salesEnd)}
                </span>
              </li>
              <li>
                <TicketIcon width={15} height={15} />
                <span>Maks. {event.maxTicketsPerOrder} tiket per pesanan</span>
              </li>
              <li>
                <ClockIcon width={15} height={15} />
                <span>Ditahan {event.holdMinutes} menit</span>
              </li>
            </ul>
          </div>

          <section className="event-desc" aria-labelledby="event-description-heading">
            <h2 id="event-description-heading">Deskripsi Event</h2>
            <p className={`event-desc__text${canExpandDesc && !descExpanded ? " is-clamped" : ""}`}>
              {description}
            </p>
            {canExpandDesc && (
              <button
                type="button"
                className="btn--link event-desc__toggle"
                onClick={() => setDescExpanded((v) => !v)}
              >
                {descExpanded ? "Tampilkan lebih sedikit" : "Selengkapnya"}
              </button>
            )}
          </section>
        </div>
      </article>

      <section className="event-tabs-card" aria-label="Detail tiket, syarat, dan denah">
        <div className="event-tabs" role="tablist" aria-label="Informasi event">
          <button
            type="button"
            role="tab"
            id="tab-btn-ticket"
            aria-selected={activeTab === "ticket"}
            aria-controls="tab-panel-ticket"
            className={`event-tab${activeTab === "ticket" ? " is-active" : ""}`}
            onClick={() => setActiveTab("ticket")}
          >
            <TicketIcon width={17} height={17} />
            <span>Tiket</span>
          </button>
          <button
            type="button"
            role="tab"
            id="tab-btn-tnc"
            aria-selected={activeTab === "tnc"}
            aria-controls="tab-panel-tnc"
            className={`event-tab${activeTab === "tnc" ? " is-active" : ""}`}
            onClick={() => setActiveTab("tnc")}
          >
            <NotesIcon width={17} height={17} />
            <span>Syarat &amp; Ketentuan</span>
          </button>
          <button
            type="button"
            role="tab"
            id="tab-btn-venue"
            aria-selected={activeTab === "venue"}
            aria-controls="tab-panel-venue"
            className={`event-tab${activeTab === "venue" ? " is-active" : ""}`}
            onClick={() => setActiveTab("venue")}
          >
            <MapIcon width={17} height={17} />
            <span>Denah</span>
          </button>
        </div>

        <div className="event-tabs-body">
          {activeTab === "ticket" && (
            <div role="tabpanel" id="tab-panel-ticket" aria-labelledby="tab-btn-ticket" className="event-tab-panel">
              {!salesStarted && (
                <p className="notice" role="status">
                  Penjualan tiket belum dibuka. Penjualan dimulai pada{" "}
                  <strong>{formatDateTime(event.salesStart)}</strong>.
                </p>
              )}
              {salesClosed && (
                <p className="alert" role="status">
                  Periode penjualan tiket untuk event ini sudah berakhir pada {formatDateTime(event.salesEnd)}.
                </p>
              )}

              {zones.length === 0 ? (
                <div className="empty">
                  <p>Penyelenggara belum menambahkan kategori atau zona tiket untuk event ini.</p>
                </div>
              ) : (
                <div className="ticket-offers">
                  {zones.map((z) => {
                    const isSeated = z.type === "SEATED";
                    const remaining = z.remainingQuota ?? 0;
                    const soldOut = !isSeated && remaining <= 0;
                    const minSeatedPrice =
                      z.priceVip && z.priceVip > 0
                        ? Math.min(z.priceRegular ?? 0, z.priceVip)
                        : (z.priceRegular ?? 0);
                    const displayPrice = isSeated ? minSeatedPrice : (z.price ?? 0);
                    const isFree = isSeated
                      ? (z.priceRegular ?? 0) === 0 && (z.priceVip ?? 0) === 0
                      : displayPrice === 0;
                    const disabled = !onSale || soldOut;

                    return (
                      <article
                        key={z.id}
                        className={`ticket-offer${disabled ? " ticket-offer--disabled" : ""}`}
                      >
                        <div className="ticket-offer__top">
                          <div className="ticket-offer__title-row">
                            <h3>{z.name}</h3>
                            <span className="pill">{isSeated ? "Kursi bernomor" : "Zona berdiri"}</span>
                          </div>
                          <p className="ticket-offer__sub">
                            {isSeated ? (
                              <>
                                Pilih kursi langsung dari denah ({z.rows ?? 0}×{z.columns ?? 0})
                                {Boolean(z.priceVip) && (
                                  <>
                                    <br />
                                    Reguler {formatRupiah(z.priceRegular ?? 0)} · VIP {formatRupiah(z.priceVip ?? 0)}
                                  </>
                                )}
                              </>
                            ) : soldOut ? (
                              "Kuota zona ini sudah habis."
                            ) : (
                              `Tersisa ${remaining} tiket · maks. ${event.maxTicketsPerOrder} per transaksi`
                            )}
                          </p>
                        </div>

                        <div className="ticket-offer__bottom">
                          <div className="ticket-offer__price">
                            {isSeated && Boolean(z.priceVip) && z.priceVip !== z.priceRegular && (
                              <small>Mulai dari</small>
                            )}
                            <strong>{isFree ? "Gratis" : formatRupiah(displayPrice)}</strong>
                          </div>
                          <button
                            type="button"
                            className="btn btn--primary"
                            disabled={disabled}
                            onClick={() => setModalZone(z)}
                          >
                            {soldOut ? "Habis" : salesClosed ? "Tutup" : !salesStarted ? "Segera" : "Beli Tiket"}
                          </button>
                        </div>
                      </article>
                    );
                  })}
                </div>
              )}
            </div>
          )}

          {activeTab === "tnc" && (
            <div role="tabpanel" id="tab-panel-tnc" aria-labelledby="tab-btn-tnc" className="event-tab-panel tnc-panel">
              <h2>Syarat dan Ketentuan</h2>
              {event.terms ? (
                <p className="tnc-panel__custom">{event.terms}</p>
              ) : (
                <ol className="tnc-list">
                  <li>
                    Pembeli wajib menunjukkan e-ticket ber-QR resmi dari <strong>{event.title}</strong> sebelum
                    memasuki area venue di <strong>{event.venueName}</strong>.
                  </li>
                  <li>
                    Satu kode QR e-ticket hanya berlaku untuk satu kali check-in di pintu masuk. Jaga kerahasiaan kode
                    QR dan jangan membagikannya kepada pihak lain.
                  </li>
                  <li>
                    Setiap transaksi hanya berlaku untuk satu zona tiket dengan batas maksimal{" "}
                    <strong>{event.maxTicketsPerOrder} tiket per pesanan</strong>.
                  </li>
                  <li>
                    Setelah menekan tombol Beli Tiket dan mengonfirmasi persiapan data, kursi atau kuota akan ditahan
                    selama <strong>{event.holdMinutes} menit</strong>. Jika pembayaran tidak diselesaikan dalam waktu
                    tersebut, pesanan kedaluwarsa otomatis dan kursi kembali tersedia.
                  </li>
                  <li>
                    Pastikan nama lengkap, email, dan nomor WhatsApp pemesan diisi dengan benar karena e-ticket dikirim
                    langsung ke kontak tersebut dan tidak dapat diubah setelah transaksi diproses.
                  </li>
                  <li>
                    Tiket yang sudah lunas tidak dapat dibatalkan secara sepihak, kecuali event dibatalkan oleh
                    penyelenggara atau terjadi keterlambatan konfirmasi pembayaran sesuai kebijakan pengembalian dana.
                  </li>
                </ol>
              )}

              <div className="tnc-cta">
                <p>Dengan melakukan pembelian tiket pada event ini, kamu menyetujui syarat dan ketentuan tersebut.</p>
                <button
                  type="button"
                  className="btn btn--primary"
                  onClick={() => setActiveTab("ticket")}
                >
                  Lihat Tiket
                </button>
              </div>
            </div>
          )}

          {activeTab === "venue" && (
            <div role="tabpanel" id="tab-panel-venue" aria-labelledby="tab-btn-venue" className="event-tab-panel venue-panel">
              <h2>Denah Venue &amp; Zona</h2>
              {event.venueMapUrl ? (
                <figure className="venue-map-figure">
                  <a href={event.venueMapUrl} target="_blank" rel="noopener">
                    <img className="venue-map" src={event.venueMapUrl} alt={`Denah ${event.venueName}: posisi panggung, zona, dan pintu masuk`} />
                  </a>
                  <figcaption className="muted">Ketuk denah untuk membukanya dalam ukuran penuh.</figcaption>
                </figure>
              ) : (
                <p className="muted">
                  Penyelenggara belum mengunggah gambar denah venue terpisah untuk {event.venueName}.
                </p>
              )}

              {seatedZones.length > 0 && (
                <div className="venue-zones">
                  <h3>Peta Kursi per Zona</h3>
                  <p className="muted">
                    Pilih zona kursi di bawah untuk membuka peta kursi interaktif dan memilih tempat dudukmu.
                  </p>
                  <div className="venue-zones__list">
                    {seatedZones.map((z) => (
                      <div key={z.id} className="venue-zone-item">
                        <div>
                          <strong>{z.name}</strong>
                          <span className="muted">
                            {z.rows ?? 0} baris × {z.columns ?? 0} kolom
                          </span>
                        </div>
                        <button
                          type="button"
                          className="btn btn--outline btn--sm"
                          disabled={!onSale}
                          onClick={() => setModalZone(z)}
                        >
                          Lihat peta kursi
                        </button>
                      </div>
                    ))}
                  </div>
                </div>
              )}
            </div>
          )}
        </div>
      </section>

      <TicketPurchaseModal
        open={modalZone !== null}
        event={event}
        zone={modalZone}
        onClose={() => setModalZone(null)}
      />

      <Modal
        open={shareOpen}
        onClose={() => setShareOpen(false)}
        className="share-modal"
        eyebrow="Ajak temanmu"
        title="Bagikan Event"
        description={event.title}
        closeLabel="Tutup jendela bagikan"
      >
          <div className="share-grid">
            <button type="button" className="share-btn" onClick={copyShareUrl}>
              <span className="share-btn__icon">
                {copied ? <CheckIcon width={20} height={20} /> : <CopyIcon width={20} height={20} />}
              </span>
              <span>{copied ? "Tautan disalin" : "Salin tautan"}</span>
            </button>
            <a
              className="share-btn"
              href={`https://wa.me/?text=${encodeURIComponent(`${shareText} - ${shareUrl}`)}`}
              target="_blank"
              rel="noopener noreferrer"
            >
              <span className="share-btn__icon">WA</span>
              <span>WhatsApp</span>
            </a>
            <a
              className="share-btn"
              href={`https://t.me/share/url?url=${encodeURIComponent(shareUrl)}&text=${encodeURIComponent(shareText)}`}
              target="_blank"
              rel="noopener noreferrer"
            >
              <span className="share-btn__icon">TG</span>
              <span>Telegram</span>
            </a>
            <a
              className="share-btn"
              href={`https://twitter.com/intent/tweet?text=${encodeURIComponent(shareText)}&url=${encodeURIComponent(shareUrl)}`}
              target="_blank"
              rel="noopener noreferrer"
            >
              <span className="share-btn__icon">X</span>
              <span>X / Twitter</span>
            </a>
          </div>
      </Modal>
    </main>
  );
}
