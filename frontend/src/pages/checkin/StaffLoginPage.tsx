import { useState, type FormEvent } from "react";
import { Navigate, useLocation } from "react-router-dom";
import { ScanIcon } from "../../components/Icons";
import { PasswordInput } from "../../components/ui/PasswordInput";
import { errorText } from "../../lib/errors";
import { useSession } from "../../lib/session";

/**
 * Halaman masuk petugas check-in (UC-13). Akun petugas dibuat oleh Event
 * Partner, jadi tidak ada tautan daftar di sini. Akun dengan role lain ditolak
 * dan langsung dikeluarkan, agar perangkat di pintu masuk tidak tertinggal
 * dalam keadaan login sebagai pembeli atau penyelenggara.
 */
export function StaffLoginPage() {
  const { user, login, logout } = useSession();
  const [email, setEmail] = useState("");
  const [password, setPassword] = useState("");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  // Pesan dari pemindai saat session dihapus server (akses petugas dicabut).
  const state: unknown = useLocation().state;
  const notice = state && typeof state === "object" && "notice" in state && typeof state.notice === "string" ? state.notice : "";

  if (user?.role === "CHECKIN_STAFF") return <Navigate to="/checkin" replace />;

  const submit = async (e: FormEvent) => {
    e.preventDefault();
    setError("");
    setBusy(true);
    try {
      const u = await login(email.trim(), password);
      if (u.role !== "CHECKIN_STAFF") {
        await logout();
        setError("Akun ini bukan akun petugas check-in. Gunakan akun yang dibuat oleh Event Partner.");
        return;
      }
      // Navigate di atas mengarahkan ke /checkin setelah session berubah.
    } catch (err) {
      setError(errorText(err, "Email atau kata sandi salah."));
    } finally {
      setBusy(false);
    }
  };

  return (
    <main className="staff-login">
      <section className="panel staff-login__card" aria-labelledby="staff-login-title">
        <span className="staff-login__icon" aria-hidden="true"><ScanIcon width={28} height={28} /></span>
        <h1 id="staff-login-title">Masuk sebagai petugas</h1>
        <p className="muted">Pakai email dan kata sandi yang diberikan Event Partner.</p>
        {notice && !user && <p className="notice" role="status">{notice}</p>}
        {user && (
          <p className="notice">Kamu sedang masuk sebagai {user.name}. Masuk dengan akun petugas akan mengganti session ini.</p>
        )}
        <form className="form" onSubmit={submit}>
          <label>Email<input required type="email" autoComplete="username" spellCheck={false} value={email} onChange={(e) => setEmail(e.target.value)} /></label>
          <label>
            Kata sandi
            <PasswordInput label="kata sandi" required autoComplete="current-password" value={password} onChange={(e) => setPassword(e.target.value)} />
          </label>
          {error && <p className="alert" role="alert">{error}</p>}
          <button className="btn btn--primary btn--block" disabled={busy}>{busy ? "Memproses…" : "Masuk"}</button>
        </form>
        <p className="muted staff-login__help">Lupa kata sandi? Hubungi Event Partner yang membuat akunmu.</p>
      </section>
    </main>
  );
}
