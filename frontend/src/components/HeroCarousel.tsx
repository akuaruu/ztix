import { useEffect, useMemo, useState } from "react";
import { Link } from "react-router-dom";
import { ArrowRightIcon, ChevronLeftIcon, ChevronRightIcon, PauseIcon, PlayIcon } from "./Icons";

interface Slide {
  title: string;
  text: string;
  cta: { label: string; to: string };
  ticket: { zone: string; seat: string; note: string };
}

const SLIDES: Slide[] = [
  {
    title: "Pilih kursimu sendiri, langsung dari denah.",
    text: "Lihat kursi yang masih kosong, pilih yang kamu mau, dan kursimu ditahan selama kamu membayar.",
    cta: { label: "Jelajah event", to: "/events" },
    ticket: { zone: "VIP", seat: "Kursi B12", note: "Ditahan 15 menit" },
  },
  {
    title: "Bayar sekarang, e-ticket QR langsung terbit.",
    text: "Bayar pakai QRIS, virtual account BCA, Mandiri, BRI, ShopeePay, atau kartu Visa. Tiketmu muncul otomatis di akunmu.",
    cta: { label: "Lihat tiket saya", to: "/tickets" },
    ticket: { zone: "Reguler", seat: "Kursi F07", note: "Lunas" },
  },
  {
    title: "Punya acara? Atur denah dan harga tiketnya sendiri.",
    text: "Buat zona kursi atau berdiri, pantau penjualan, dan cek tiket di pintu masuk dengan QR.",
    cta: { label: "Mulai buat event", to: "/organizer" },
    ticket: { zone: "Festival", seat: "Berdiri", note: "Sisa 320 tiket" },
  },
];

const INTERVAL_MS = 6000;

export function HeroCarousel() {
  const [index, setIndex] = useState(0);
  const [playing, setPlaying] = useState(true);
  const [held, setHeld] = useState(false); // hover atau fokus di dalam carousel
  const reduceMotion = useMemo(() => window.matchMedia("(prefers-reduced-motion: reduce)").matches, []);

  useEffect(() => {
    if (!playing || held || reduceMotion) return;
    const t = setInterval(() => setIndex((i) => (i + 1) % SLIDES.length), INTERVAL_MS);
    return () => clearInterval(t);
  }, [playing, held, reduceMotion]);

  const go = (n: number) => setIndex((n + SLIDES.length) % SLIDES.length);

  return (
    <section
      className="hero"
      aria-roledescription="carousel"
      aria-label="Sorotan"
      onMouseEnter={() => setHeld(true)}
      onMouseLeave={() => setHeld(false)}
      onFocus={() => setHeld(true)}
      onBlur={() => setHeld(false)}
    >
      <div className="hero__viewport">
        <div className="hero__track" style={{ transform: `translateX(-${index * 100}%)` }} aria-live={playing && !held ? "off" : "polite"}>
          {SLIDES.map((s, i) => (
            <div
              key={s.title}
              className="hero-slide"
              role="group"
              aria-roledescription="slide"
              aria-label={`${i + 1} dari ${SLIDES.length}`}
              aria-hidden={i !== index}
            >
              <div className="hero-slide__copy">
                <h2>{s.title}</h2>
                <p>{s.text}</p>
                <Link to={s.cta.to} className="btn btn--light" tabIndex={i === index ? 0 : -1}>
                  {s.cta.label}
                  <ArrowRightIcon />
                </Link>
              </div>

              <div className="ticket-art" aria-hidden="true">
                <div className="ticket-art__body">
                  <div className="ticket-art__top">
                    <span className="ticket-art__zone">{s.ticket.zone}</span>
                    <strong>{s.ticket.seat}</strong>
                    <span>{s.ticket.note}</span>
                  </div>
                  <div className="ticket-art__bottom">
                    <span>E-ticket</span>
                    <i className="ticket-art__qr" />
                  </div>
                </div>
              </div>
            </div>
          ))}
        </div>

        <div className="hero__dots">
          {SLIDES.map((s, i) => (
            <button
              key={s.title}
              type="button"
              className="hero__dot"
              aria-label={`Ke slide ${i + 1}`}
              aria-current={i === index}
              onClick={() => go(i)}
            />
          ))}
          <button
            type="button"
            className="hero__pause"
            aria-label={playing ? "Jeda pergantian otomatis" : "Putar pergantian otomatis"}
            onClick={() => setPlaying((p) => !p)}
          >
            {playing ? <PauseIcon /> : <PlayIcon />}
          </button>
        </div>
      </div>

      <button type="button" className="hero__arrow hero__arrow--prev" aria-label="Banner sebelumnya" onClick={() => go(index - 1)}>
        <ChevronLeftIcon />
      </button>
      <button type="button" className="hero__arrow hero__arrow--next" aria-label="Banner berikutnya" onClick={() => go(index + 1)}>
        <ChevronRightIcon />
      </button>
    </section>
  );
}