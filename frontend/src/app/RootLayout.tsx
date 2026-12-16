import { Suspense } from "react";
import { Link, Outlet, ScrollRestoration, useMatches, useRouteError } from "react-router-dom";
import { Footer } from "../components/Footer";
import { Navbar } from "../components/Navbar";

/**
 * Bagaimana kerangka situs ditampilkan, diatur per route lewat `handle`:
 * - "site" (bawaan): navbar dan footer.
 * - "focus": navbar tanpa footer, misalnya checkout dan dashboard.
 * - "bare": tanpa navbar dan footer, misalnya halaman masuk dan area petugas.
 */
export type Chrome = "site" | "focus" | "bare";
export interface RouteHandle {
  chrome?: Chrome;
}

function useChrome(): Chrome {
  const matches = useMatches();
  for (const match of [...matches].reverse()) {
    const chrome = (match.handle as RouteHandle | undefined)?.chrome;
    if (chrome) return chrome;
  }
  return "site";
}

export function PageFallback() {
  return <main className="page"><p className="muted" role="status">Memuat halaman…</p></main>;
}

export function RootLayout() {
  const chrome = useChrome();
  return (
    <>
      <a className="skip" href="#konten">Lewati ke konten</a>
      {chrome !== "bare" && <Navbar />}
      <div id="konten" className={chrome === "bare" ? "auth-shell" : undefined}>
        <Suspense fallback={<PageFallback />}>
          <Outlet />
        </Suspense>
      </div>
      {chrome === "site" && <Footer />}
      <ScrollRestoration />
    </>
  );
}

export function NotFoundPage() {
  return (
    <main className="page page--narrow">
      <h1>Halaman tidak ditemukan</h1>
      <p>Alamat yang kamu buka tidak ada atau sudah dipindahkan.</p>
      <Link className="btn btn--primary" to="/">Ke beranda</Link>
    </main>
  );
}

/** Ditampilkan bila halaman gagal dimuat, misalnya bundel lama setelah deploy baru. */
export function RouteError() {
  const err = useRouteError();
  if (import.meta.env.DEV) console.error(err);
  return (
    <main className="page page--narrow">
      <h1>Halaman gagal dimuat</h1>
      <p>Terjadi kesalahan saat membuka halaman ini. Muat ulang untuk mencoba lagi.</p>
      <button type="button" className="btn btn--primary" onClick={() => window.location.reload()}>Muat ulang</button>
    </main>
  );
}
