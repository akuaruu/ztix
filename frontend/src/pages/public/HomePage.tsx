import { useEffect, useMemo, useState } from "react";
import { Link } from "react-router-dom";
import { api } from "../../api/client";
import type { EventSummary } from "../../api/types";
import { CategoryTiles } from "../../components/CategoryBar";
import { EventCard, EventCardSkeleton } from "../../components/EventCard";
import { Hero } from "../../components/Hero";
import { isSalesClosed } from "../../lib/eventUi";
import { SITE, waLink } from "../../lib/site";

const STEPS = [
  { title: "Pilih kursi dari denah", text: "Pilih zona, lalu klik kursi yang masih kosong. Kursi VIP dan Reguler dibedakan warna dan simbol." },
  { title: "Bayar sebelum waktu habis", text: "Kursimu ditahan selama kamu membayar lewat QRIS atau virtual account. Hitung mundurnya terlihat di layar." },
  { title: "Tunjukkan QR di pintu masuk", text: "E-ticket terbit begitu pembayaran masuk. Petugas memindai QR-nya, dan satu QR hanya berlaku sekali." },
];

/** Beranda (FR-06): hero + pencarian, kategori, event terdekat, cara membeli, ajakan penyelenggara. */
export function HomePage() {
  const [events, setEvents] = useState<EventSummary[] | null>(null);
  const [failed, setFailed] = useState(false);

  useEffect(() => {
    api.events().then(setEvents).catch(() => {
      setFailed(true);
      setEvents([]);
    });
  }, []);

  const open = useMemo(() => (events ?? []).filter((e) => !isSalesClosed(e)), [events]);
  const upcoming = useMemo(() => [...open].sort((a, b) => Date.parse(a.startAt) - Date.parse(b.startAt)).slice(0, 8), [open]);

  return (
    <main className="home">
      <Hero />

      <section className="container" aria-labelledby="judul-kategori">
        <h2 id="judul-kategori" className="section-title">Cari berdasarkan jenis acara</h2>
        <CategoryTiles events={events === null ? null : open} />
      </section>

      <section className="container" aria-labelledby="judul-terdekat">
        <div className="section-head">
          <h2 id="judul-terdekat" className="section-title">Event terdekat</h2>
          <Link to="/events" className="section-head__link">Lihat semua event</Link>
        </div>
        {events === null ? (
          <ul className="event-grid">{Array.from({ length: 4 }, (_, i) => <li key={i}><EventCardSkeleton /></li>)}</ul>
        ) : failed ? (
          <p className="alert" role="alert">Daftar event gagal dimuat. Muat ulang halaman untuk mencoba lagi.</p>
        ) : upcoming.length === 0 ? (
          <p className="empty">Belum ada event yang sedang dijual. Cek lagi nanti.</p>
        ) : (
          <ul className="event-grid">{upcoming.map((e) => <li key={e.id}><EventCard event={e} /></li>)}</ul>
        )}
      </section>

      <section className="container" aria-labelledby="judul-cara">
        <h2 id="judul-cara" className="section-title">Cara membeli tiket</h2>
        <ol className="steps">
          {STEPS.map((s) => (
            <li key={s.title}>
              <h3>{s.title}</h3>
              <p>{s.text}</p>
            </li>
          ))}
        </ol>
      </section>

      <section className="container" aria-labelledby="cta-judul">
        <div className="cta-band">
          <div>
            <h2 id="cta-judul">Punya acara? Susun denah kursinya sendiri.</h2>
            <p>Atur zona kursi atau berdiri, tentukan harga Reguler dan VIP, lalu pantau penjualan dari satu dashboard.</p>
          </div>
          <div className="cta-band__actions">
            <Link to="/organizer" className="btn btn--primary">Mulai jual tiket</Link>
            {SITE.whatsapp && (
              <a className="btn btn--outline" href={waLink(SITE.whatsapp, `Halo tim ${SITE.name}, saya ingin menjual tiket event.`)} target="_blank" rel="noopener noreferrer">
                Tanya dulu
              </a>
            )}
          </div>
        </div>
      </section>
    </main>
  );
}