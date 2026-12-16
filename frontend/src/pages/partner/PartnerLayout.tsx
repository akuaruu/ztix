import { Suspense } from "react";
import { Link, NavLink, Outlet } from "react-router-dom";
import { GridIcon, PlusIcon, ReceiptIcon } from "../../components/Icons";
import { SkeletonRows } from "../../components/ui/States";
import { useSession } from "../../lib/session";

/**
 * Kerangka dashboard Event Partner (UC-02 s.d. UC-04, UC-14). Navigasi samping
 * di layar lebar, berubah menjadi baris tab di ponsel. Penyelenggara yang belum
 * diverifikasi tidak memanggil API penyelenggara sama sekali (AC-09).
 */
export function PartnerLayout() {
  const { user } = useSession();

  if (!user?.verified) {
    return (
      <main className="page page--narrow">
        <h1>Menunggu verifikasi</h1>
        <p>Akun Event Partner kamu sedang ditinjau admin. Setelah diverifikasi, kamu bisa membuat event, menyusun layout zona, dan memantau penjualan.</p>
      </main>
    );
  }

  const link = ({ isActive }: { isActive: boolean }) => `partner-nav__link${isActive ? " is-active" : ""}`;

  return (
    <div className="partner-shell">
      <aside className="partner-nav" aria-label="Menu Event Partner">
        <p className="partner-nav__who">
          <strong>{user.name}</strong>
          <span>Event Partner</span>
        </p>
        <nav>
          <ul>
            <li><NavLink to="/organizer" end className={link}><GridIcon /> Event saya</NavLink></li>
            <li><NavLink to="/organizer/transactions" className={link}><ReceiptIcon /> Transaksi</NavLink></li>
          </ul>
        </nav>
        <Link to="/organizer/events/new" className="btn btn--primary btn--sm partner-nav__cta"><PlusIcon /> Buat event</Link>
      </aside>
      <main className="partner-main">
        <Suspense fallback={<SkeletonRows label="Memuat halaman" />}>
          <Outlet />
        </Suspense>
      </main>
    </div>
  );
}
