import type { ReactNode } from "react";
import { Link, Navigate, useLocation } from "react-router-dom";
import type { Role } from "../api/types";
import { homeFor } from "../lib/format";
import { nextParam } from "../lib/navigation";
import { useSession } from "../lib/session";

/** Halaman masuk yang sesuai untuk tiap role. Petugas punya halaman masuk sendiri. */
const loginFor: Record<Role, string> = {
  BUYER: "/auth?o=login",
  ADMIN: "/auth?o=login",
  ORGANIZER: "/partner/login",
  CHECKIN_STAFF: "/checkin/login",
};

function Loading() {
  return <main className="page"><p className="muted" role="status">Memuat…</p></main>;
}

export function RequireAuth({ children }: { children: ReactNode }) {
  const { user, loading } = useSession();
  const { pathname, search } = useLocation();
  if (loading) return <Loading />;
  if (!user) return <Navigate to={`/auth?o=login&${nextParam(pathname, search)}`} replace />;
  return <>{children}</>;
}

/**
 * Pemeriksaan role di sisi klien hanya untuk navigasi. Otorisasi sebenarnya
 * tetap di backend (requireRole), dan data milik orang lain dijawab 404.
 */
export function RequireRole({ role, children }: { role: Role; children: ReactNode }) {
  const { user, loading } = useSession();
  const { pathname, search } = useLocation();
  if (loading) return <Loading />;
  if (!user) {
    const login = loginFor[role];
    return <Navigate to={`${login}${login.includes("?") ? "&" : "?"}${nextParam(pathname, search)}`} replace />;
  }
  if (user.role !== role) {
    return (
      <main className="page page--narrow">
        <h1>Halaman tidak tersedia</h1>
        <p>Halaman ini tidak tersedia untuk akunmu.</p>
        <Link className="btn btn--primary" to={homeFor(user.role)}>Ke halaman utamamu</Link>
      </main>
    );
  }
  return <>{children}</>;
}
