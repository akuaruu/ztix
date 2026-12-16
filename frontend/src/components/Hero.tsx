import { useState, type FormEvent } from "react";
import { useNavigate } from "react-router-dom";
import { SITE } from "../lib/site";
import { SearchIcon } from "./Icons";

/** Ilustrasi denah kursi. a tersedia, v VIP, p pilihan, s terjual, h ditahan, titik = lorong. */
const SEAT_ART = ["vvvv.vvvv", "vvpp.vvvs", "aaaa.aaha", "aasa.aaaa", "aaaa.saaa"];

function SeatArt() {
  return (
    <div className="seat-art" aria-hidden="true">
      <div className="seat-art__stage">PANGGUNG</div>
      <div className="seat-art__grid">
        {SEAT_ART.flatMap((row, r) =>
          [...row].map((ch, c) => (
            <i key={`${r}-${c}`} className={`seat-art__cell seat-art__cell--${ch === "." ? "aisle" : ch}`}>
              {ch === "p" ? "✓" : ""}
            </i>
          )),
        )}
      </div>
      <p className="seat-art__caption">Kursi B3 dan B4 · VIP dipilih</p>
    </div>
  );
}

/** Hero dua kolom: judul + pencarian di kiri, denah kursi di kanan. */
export function Hero() {
  const nav = useNavigate();
  const [query, setQuery] = useState("");

  const search = (e: FormEvent) => {
    e.preventDefault();
    const q = query.trim();
    nav(q ? `/events?q=${encodeURIComponent(q)}` : "/events");
  };

  return (
    <section className="hero" aria-labelledby="hero-judul">
      <div className="container hero__inner">
        <div className="hero__copy">
          <h1 id="hero-judul">Pilih kursimu sendiri, langsung dari denah.</h1>
          <p>Lihat kursi yang masih kosong, pilih yang kamu mau, dan kursimu kami tahan selama kamu membayar. E-ticket QR terbit begitu pembayaran masuk.</p>
          <form className="hero__search" role="search" onSubmit={search}>
            <input
              type="search"
              placeholder={`Cari event atau lokasi di ${SITE.name}`}
              aria-label="Cari event"
              value={query}
              onChange={(e) => setQuery(e.target.value)}
            />
            <button type="submit" className="btn btn--light">
              <SearchIcon />
              <span>Cari</span>
            </button>
          </form>
        </div>
        <SeatArt />
      </div>
    </section>
  );
}