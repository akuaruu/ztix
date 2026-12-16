import { Outlet, useNavigate } from "react-router-dom";
import logoUrl from "../../assets/brand/logo-ztix.png";
import { LogOutIcon } from "../../components/Icons";
import { useSession } from "../../lib/session";

/**
 * Kerangka khusus petugas check-in: tanpa navbar dan footer situs, karena
 * akun petugas hanya boleh memindai tiket. Layar penuh, cocok untuk ponsel
 * yang dipegang di pintu masuk.
 */
export function StaffLayout() {
  const { user, logout } = useSession();
  const nav = useNavigate();

  return (
    <div className="staff-shell">
      <header className="staff-bar">
        <span className="brand staff-bar__brand">
          <img src={logoUrl} alt="" className="brand__logo" width={32} height={32} decoding="async" />
          ZTix <span>Check-in</span>
        </span>
        {user && (
          <div className="staff-bar__user">
            <span className="staff-bar__name">{user.name}</span>
            <button
              type="button"
              className="btn btn--outline btn--sm"
              onClick={async () => {
                await logout();
                nav("/checkin/login", { replace: true });
              }}
            >
              <LogOutIcon width={16} height={16} /> Keluar
            </button>
          </div>
        )}
      </header>
      <Outlet />
    </div>
  );
}
