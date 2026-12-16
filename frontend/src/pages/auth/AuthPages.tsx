import { useEffect, useState, type ClipboardEvent, type FormEvent } from "react";
import { Link, useNavigate, useSearchParams } from "react-router-dom";
import { api, ApiError } from "../../api/client";
import logoUrl from "../../assets/brand/logo-ztix.png";
import { ChevronLeftIcon, MailIcon } from "../../components/Icons";
import { homeFor } from "../../lib/format";
import { isInternalPath } from "../../lib/navigation";
import { useSession } from "../../lib/session";
// ---------- Autentikasi (FR-01) ----------

type AuthMode = "login" | "register";
type AuthAudience = "buyer" | "partner";

const authErrorText: Record<string, string> = {
  google_unavailable: "Login Google belum dikonfigurasi. Silakan coba lagi nanti.",
  google_cancelled: "Proses login Google dibatalkan.",
  google_account_unavailable: "Akun Google belum terdaftar atau tidak dapat digunakan untuk akun ini.",
  google_failed: "Login Google gagal. Silakan coba lagi.",
};

function preventPasswordClipboard(event: ClipboardEvent<HTMLInputElement>) {
  event.preventDefault();
}

function AuthPage({ audience, mode }: { audience: AuthAudience; mode: AuthMode }) {
  const { login } = useSession();
  const nav = useNavigate();
  const [params] = useSearchParams();
  const [step, setStep] = useState(1);
  const [f, setF] = useState({ name: "", email: "", emailConfirmation: "", phone: "", password: "", passwordConfirmation: "" });
  const [agreed, setAgreed] = useState(false);
  const [busy, setBusy] = useState(false);
  const oauthError = authErrorText[params.get("error") ?? ""] ?? "";
  const [error, setError] = useState(oauthError);
  const [emailFlow, setEmailFlow] = useState(false);
  const isPartner = audience === "partner";
  const isBuyerChoice = audience === "buyer" && !emailFlow;
  const next = params.get("next");
  const safeNext = isInternalPath(next) ? next : null;
  const nextSearch = safeNext ? `&next=${encodeURIComponent(safeNext)}` : "";
  const buyerLogin = `/auth?o=login${nextSearch}`;
  const buyerRegister = `/auth?o=register${nextSearch}`;
  const partnerLogin = `/partner/login${safeNext ? `?next=${encodeURIComponent(safeNext)}` : ""}`;
  const partnerAuth = isPartner
    ? mode === "register" ? partnerLogin : `/partner/register${safeNext ? `?next=${encodeURIComponent(safeNext)}` : ""}`
    : mode === "register"
      ? `/partner/register${safeNext ? `?next=${encodeURIComponent(safeNext)}` : ""}`
      : partnerLogin;
  const googleURL = `/api/auth/google/start?${new URLSearchParams({
    intent: mode,
    next: safeNext ?? "/",
  }).toString()}`;

  useEffect(() => {
    setEmailFlow(false);
    setStep(1);
    setAgreed(false);
    setF({ name: "", email: "", emailConfirmation: "", phone: "", password: "", passwordConfirmation: "" });
    setError(oauthError);
  }, [mode, oauthError]);

  const submit = async (e: FormEvent) => {
    e.preventDefault();
    setError("");
    if (mode === "register" && isPartner && step === 1) {
      if (f.email.trim().toLowerCase() !== f.emailConfirmation.trim().toLowerCase()) {
        setError("Konfirmasi email belum sama. Periksa kembali alamat emailmu.");
        return;
      }
      if (f.password !== f.passwordConfirmation) {
        setError("Konfirmasi kata sandi belum sama. Periksa kembali kata sandimu.");
        return;
      }
      setStep(2);
      return;
    }

    if (mode === "register" && !isPartner && f.password !== f.passwordConfirmation) {
      setError("Konfirmasi kata sandi belum sama. Periksa kembali kata sandimu.");
      return;
    }

    if (mode === "register" && isPartner && !agreed) {
      setError("Setujui ketentuan pendaftaran sebelum melanjutkan.");
      return;
    }

    setBusy(true);
    try {
      if (mode === "register") await api.register(f.name, f.email, f.phone, f.password, isPartner ? "ORGANIZER" : "BUYER");
      const user = await login(f.email, f.password);
      nav(safeNext ?? homeFor(user.role));
    } catch (err) {
      setError(err instanceof ApiError ? err.body.message : "Terjadi kesalahan.");
    } finally {
      setBusy(false);
    }
  };

  return (
    <main className="auth-page">
      <div className={`auth-layout${isBuyerChoice ? " auth-layout--choice" : ""}`}>
        <aside className={`auth-showcase${isPartner ? "" : " auth-showcase--buyer"}`}>
          <Link className="auth-brand" to="/" aria-label="ZTix beranda"><img src={logoUrl} alt="" className="brand__logo" width={28} height={28} decoding="async" />ZTix</Link>
          <div className="auth-showcase__copy">
            <p className="auth-eyebrow">{isPartner ? "UNTUK EVENT PARTNER" : "TIKET EVENT, LEBIH MUDAH"}</p>
            <h1>{isPartner ? "Mulai kelola event bersama ZTix." : "New Era of Ticketing Partner"}</h1>
            <p>{isPartner
              ? "Buat akun Event Partner untuk mengatur event dan memantau penjualan tiket."
              : "Nikmati kemudahan transaksi yang cepat, aman, dan tanpa ribet."}</p>
          </div>
          {isPartner && <div className="auth-showcase__note">
            <span aria-hidden="true">✓</span>
            <p>Akun Event Partner aktif setelah diverifikasi admin.</p>
          </div>}
        </aside>

        <section className={`auth-card${isBuyerChoice ? " auth-card--choice" : ""}`} aria-labelledby="auth-title">
          <div className="auth-card__inner">
            <Link className="auth-brand auth-brand--mobile" to="/" aria-label="ZTix beranda"><img src={logoUrl} alt="" className="brand__logo" width={28} height={28} decoding="async" />ZTix</Link>
            {audience === "buyer" && <nav className="auth-tabs" aria-label="Masuk atau daftar">
              <Link to={buyerLogin} aria-current={mode === "login" ? "page" : undefined} className={mode === "login" ? "is-active" : undefined}>Masuk</Link>
              <Link to={buyerRegister} aria-current={mode === "register" ? "page" : undefined} className={mode === "register" ? "is-active" : undefined}>Daftar</Link>
            </nav>}

            {isBuyerChoice ? (
              <>
                <h2 id="auth-title" className="visually-hidden">{mode === "login" ? "Masuk sebagai pembeli" : "Daftar sebagai pembeli"}</h2>
                <div className="auth-options">
                  <a className="btn btn--outline btn--block auth-method" href={googleURL}>
                    <GoogleMark />
                    {mode === "login" ? "Masuk" : "Daftar"} dengan Google
                  </a>
                  <button type="button" className="btn btn--outline btn--block auth-method" onClick={() => { setEmailFlow(true); setError(""); }}>
                    <MailIcon />
                    {mode === "login" ? "Masuk" : "Daftar"} dengan Email
                  </button>
                  <div className="auth-divider"><span>Kamu penyelenggara event?</span></div>
                  <Link className="btn btn--outline btn--block auth-method" to={partnerAuth}>
                    <PartnerMark />
                    {mode === "login" ? "Masuk" : "Daftar"} sebagai Event Partner
                  </Link>
                </div>
                {error && <p className="alert" role="alert">{error}</p>}
              </>
            ) : (
              <>
                <p className="auth-eyebrow">{isPartner ? "AKUN EVENT PARTNER" : "AKUN PEMBELI"}</p>
                <h2 id="auth-title">
                  {mode === "login"
                    ? (isPartner ? "Masuk sebagai Event Partner" : "Masuk dengan Email")
                    : (isPartner ? "Daftar sebagai Event Partner" : "Daftar dengan Email")}
                </h2>
                <p className="auth-card__description">
                  {mode === "login"
                    ? "Masukkan email dan kata sandi untuk melanjutkan."
                    : isPartner
                      ? "Isi data akun dan kontak untuk mulai menjual tiket event."
                      : "Buat akun pembeli agar pesanan dan e-ticket tersimpan di satu tempat."}
                </p>
                {!isPartner && <button type="button" className="auth-back" onClick={() => { setEmailFlow(false); setError(""); }}>
                  <ChevronLeftIcon /> Pilih metode lain
                </button>}
                <form className="form auth-form" onSubmit={submit}>
                  {mode === "register" && !isPartner && (
                    <>
                      <label>Nama lengkap<input required name="name" autoComplete="name" value={f.name} onChange={(e) => setF({ ...f, name: e.target.value })} /></label>
                      <label>Email<input required name="email" type="email" autoComplete="email" spellCheck={false} value={f.email} onChange={(e) => setF({ ...f, email: e.target.value })} /></label>
                      <label>Nomor WhatsApp (opsional)<input name="phone" type="tel" inputMode="tel" autoComplete="tel" value={f.phone} onChange={(e) => setF({ ...f, phone: e.target.value })} /></label>
                      <label>Kata sandi
                        <input required name="password" type="password" minLength={10} autoComplete="new-password" value={f.password} onCopy={preventPasswordClipboard} onCut={preventPasswordClipboard} onPaste={preventPasswordClipboard} onChange={(e) => setF({ ...f, password: e.target.value })} />
                        <span className="auth-field-help">Salin-tempel tidak tersedia; ketik kata sandi secara langsung.</span>
                      </label>
                      <label>Konfirmasi kata sandi<input required name="passwordConfirmation" type="password" minLength={10} autoComplete="new-password" value={f.passwordConfirmation} onCopy={preventPasswordClipboard} onCut={preventPasswordClipboard} onPaste={preventPasswordClipboard} onChange={(e) => setF({ ...f, passwordConfirmation: e.target.value })} /></label>
                    </>
                  )}
                  {mode === "register" && isPartner && step === 1 && (
                    <>
                      <label>Nama Event Partner
                        <input required name="name" autoComplete="name" value={f.name} onChange={(e) => setF({ ...f, name: e.target.value })} />
                        <span className="auth-field-help">Nama ini akan ditampilkan pada halaman event.</span>
                      </label>
                      <label>Email<input required name="email" type="email" autoComplete="email" spellCheck={false} value={f.email} onChange={(e) => setF({ ...f, email: e.target.value })} /></label>
                      <label>Konfirmasi email<input required name="emailConfirmation" type="email" autoComplete="email" spellCheck={false} value={f.emailConfirmation} onChange={(e) => setF({ ...f, emailConfirmation: e.target.value })} /></label>
                      <label>Nomor WhatsApp<input required name="phone" type="tel" inputMode="tel" autoComplete="tel" value={f.phone} onChange={(e) => setF({ ...f, phone: e.target.value })} /></label>
                      <label>Kata sandi
                        <input required name="password" type="password" minLength={10} autoComplete="new-password" value={f.password} onCopy={preventPasswordClipboard} onCut={preventPasswordClipboard} onPaste={preventPasswordClipboard} onChange={(e) => setF({ ...f, password: e.target.value })} />
                        <span className="auth-field-help">Salin-tempel tidak tersedia; ketik kata sandi secara langsung.</span>
                      </label>
                      <label>Konfirmasi kata sandi<input required name="passwordConfirmation" type="password" minLength={10} autoComplete="new-password" value={f.passwordConfirmation} onCopy={preventPasswordClipboard} onCut={preventPasswordClipboard} onPaste={preventPasswordClipboard} onChange={(e) => setF({ ...f, passwordConfirmation: e.target.value })} /></label>
                    </>
                  )}
                  {mode === "login" && (
                    <>
                      <label>Email<input required name="email" type="email" autoComplete="username" spellCheck={false} value={f.email} onChange={(e) => setF({ ...f, email: e.target.value })} /></label>
                      <label>Kata sandi<input required name="password" type="password" autoComplete="current-password" value={f.password} onChange={(e) => setF({ ...f, password: e.target.value })} /></label>
                    </>
                  )}
                  {mode === "register" && isPartner && step === 2 && (
                    <div className="auth-terms">
                      <h3>Sebelum mendaftar</h3>
                      <p>Akun Event Partner perlu diverifikasi admin sebelum kamu dapat membuat event.</p>
                      <label className="check">
                        <input type="checkbox" required checked={agreed} onChange={(e) => setAgreed(e.target.checked)} />
                        Saya menyetujui ketentuan pendaftaran tersebut.
                      </label>
                    </div>
                  )}
                  {error && <p className="alert" role="alert">{error}</p>}
                  {mode === "register" && isPartner && step === 2 && (
                    <button type="button" className="btn btn--outline btn--block" onClick={() => { setStep(1); setError(""); }}>Kembali ke data akun</button>
                  )}
                  <button className="btn btn--primary btn--block" disabled={busy}>
                    {busy ? "Memproses…" : mode === "login" ? "Masuk" : isPartner && step === 1 ? "Lanjutkan" : isPartner ? "Daftar sebagai Event Partner" : "Daftar"}
                  </button>
                </form>
                <div className="auth-card__switch">
                  {isPartner
                    ? <p>Ingin membeli tiket? <Link to={buyerLogin}>Masuk sebagai pembeli</Link></p>
                    : <p>Kamu penyelenggara event? <Link to={partnerAuth}>{mode === "login" ? "Masuk sebagai Event Partner" : "Daftar sebagai Event Partner"}</Link></p>}
                </div>
              </>
            )}
          </div>
        </section>
      </div>
    </main>
  );
}

function GoogleMark() {
  return <span className="auth-google__mark" aria-hidden="true">G</span>;
}

function PartnerMark() {
  return <svg className="auth-partner__mark" viewBox="0 0 24 24" aria-hidden="true" focusable="false">
    <circle cx="9" cy="8" r="3" />
    <path d="M3.5 19v-1.5a5.5 5.5 0 0 1 11 0V19M16 5.5a3 3 0 0 1 0 5.8M17 14a4.5 4.5 0 0 1 3.5 4.4V19" />
  </svg>;
}

export function BuyerAuthPage() {
  const [params] = useSearchParams();
  return <AuthPage audience="buyer" mode={params.get("o") === "register" ? "register" : "login"} />;
}

export function PartnerLoginPage() {
  return <AuthPage audience="partner" mode="login" />;
}

export function PartnerRegisterPage() {
  return <AuthPage audience="partner" mode="register" />;
}
