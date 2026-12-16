import { useState, type FormEvent } from "react";
import { Link } from "react-router-dom";
import { EyeIcon, EyeOffIcon, LockIcon, UserIcon } from "../../components/Icons";
import { useSession } from "../../lib/session";
import { validateFullName, validatePhoneDigits } from "../../lib/validation";

type ProfileTab = "profile" | "password";

/** Halaman Pengaturan Akun (mengacu Referensi/profil pembeli/Profil - Eratix). */
export function ProfilePage() {
  const { user } = useSession();
  const [tab, setTab] = useState<ProfileTab>("profile");

  const [name, setName] = useState(user?.name ?? "");
  const [phoneDigits, setPhoneDigits] = useState(() => (user?.phone ? user.phone.replace(/^\+?62|^0/, "") : ""));
  const [phoneNonDigitHint, setPhoneNonDigitHint] = useState("");
  const [profileTouched, setProfileTouched] = useState({ name: false, phone: false });
  const [profileMsg, setProfileMsg] = useState("");

  const [pw, setPw] = useState({ current: "", next: "", confirm: "" });
  const [pwTouched, setPwTouched] = useState({ current: false, next: false, confirm: false });
  const [showPw, setShowPw] = useState({ current: false, next: false, confirm: false });
  const [pwMsg, setPwMsg] = useState("");

  if (!user) return null;

  const nameErr = profileTouched.name ? validateFullName(name) : "";
  const phoneErr = phoneNonDigitHint || (profileTouched.phone && phoneDigits ? validatePhoneDigits(phoneDigits) : "");

  const currentErr = pwTouched.current && !pw.current ? "Kata sandi lama wajib diisi." : "";
  const nextErr =
    pwTouched.next && pw.next.length < 10 ? "Kata sandi baru minimal 10 karakter." : "";
  const confirmErr =
    pwTouched.confirm && pw.confirm !== pw.next ? "Konfirmasi kata sandi baru belum sama." : "";

  const handlePhoneChange = (raw: string) => {
    const hasNonDigit = /[^0-9]/.test(raw);
    const digits = raw.replace(/\D/g, "");
    setPhoneNonDigitHint(hasNonDigit ? "Nomor handphone hanya boleh berisi angka." : "");
    setPhoneDigits(digits);
    setProfileMsg("");
  };

  const submitProfile = (e: FormEvent) => {
    e.preventDefault();
    setProfileTouched({ name: true, phone: true });
    setProfileMsg("");
    const nErr = validateFullName(name);
    const pErr = phoneDigits ? validatePhoneDigits(phoneDigits) : "";
    if (nErr || pErr) return;
    setProfileMsg("Data profil tervalidasi. Pembaruan profil permanen ke server akan tersedia pada pembaruan berikutnya; kamu tetap dapat mengubah kontak pemesan langsung saat checkout.");
  };

  const submitPassword = (e: FormEvent) => {
    e.preventDefault();
    setPwTouched({ current: true, next: true, confirm: true });
    setPwMsg("");
    if (!pw.current || pw.next.length < 10 || pw.confirm !== pw.next) return;
    setPwMsg("Validasi kata sandi berhasil. Fitur ubah kata sandi ke server akan aktif setelah endpoint tersedia.");
  };

  return (
    <main className="page profile-page">
      <div className="page-head">
        <div>
          <h1>Pengaturan Akun</h1>
          <p className="muted">Kelola informasi profil dan keamanan akun {user.name}.</p>
        </div>
        {user.role === "BUYER" && (
          <Link to="/tickets" className="btn btn--outline btn--sm">
            Transaksi &amp; Tiketku
          </Link>
        )}
      </div>

      <div className="profile-tabs" role="tablist" aria-label="Pengaturan akun">
        <button
          type="button"
          role="tab"
          id="tab-profile"
          aria-selected={tab === "profile"}
          aria-controls="panel-profile"
          className={`profile-tab${tab === "profile" ? " is-active" : ""}`}
          onClick={() => setTab("profile")}
        >
          <UserIcon width={17} height={17} />
          <span>Profil</span>
        </button>
        <button
          type="button"
          role="tab"
          id="tab-password"
          aria-selected={tab === "password"}
          aria-controls="panel-password"
          className={`profile-tab${tab === "password" ? " is-active" : ""}`}
          onClick={() => setTab("password")}
        >
          <LockIcon width={17} height={17} />
          <span>Kata Sandi</span>
        </button>
      </div>

      {tab === "profile" ? (
        <section
          role="tabpanel"
          id="panel-profile"
          aria-labelledby="tab-profile"
          className="panel profile-card"
        >
          <header className="profile-card__head">
            <h2>Informasi Profil</h2>
            <p className="muted">Pastikan nama dan nomor handphone sesuai identitasmu untuk kelancaran check-in dan notifikasi e-ticket.</p>
          </header>

          <form className="form profile-form" onSubmit={submitProfile} noValidate>
            <div className="profile-grid">
              <div className="field">
                <label htmlFor="profile-name">
                  Nama Lengkap <span className="req">*</span>
                </label>
                <input
                  id="profile-name"
                  type="text"
                  autoComplete="name"
                  placeholder="Nama sesuai KTP / identitas"
                  aria-invalid={Boolean(nameErr)}
                  className={nameErr ? "input--error" : undefined}
                  value={name}
                  onChange={(e) => {
                    setName(e.target.value);
                    setProfileMsg("");
                  }}
                  onBlur={() => setProfileTouched((t) => ({ ...t, name: true }))}
                />
                {nameErr ? (
                  <p className="field-error" role="alert">{nameErr}</p>
                ) : (
                  <p className="field-help">Nama sesuai KTP / identitas resmi.</p>
                )}
              </div>

              <div className="field">
                <label htmlFor="profile-email">Email</label>
                <input
                  id="profile-email"
                  type="email"
                  value={user.email}
                  readOnly
                  className="input--readonly"
                />
                <p className="field-help">Email akun terdaftar untuk pengiriman e-ticket.</p>
              </div>

              <div className="field">
                <label htmlFor="profile-phone">No Handphone</label>
                <div className={`phone-input${phoneErr ? " is-error" : ""}`}>
                  <span className="phone-input__prefix" aria-hidden="true">ID +62</span>
                  <input
                    id="profile-phone"
                    type="tel"
                    inputMode="numeric"
                    autoComplete="tel-national"
                    placeholder="81234567890"
                    aria-invalid={Boolean(phoneErr)}
                    value={phoneDigits}
                    onChange={(e) => handlePhoneChange(e.target.value)}
                    onBlur={() => setProfileTouched((t) => ({ ...t, phone: true }))}
                  />
                </div>
                {phoneErr ? (
                  <p className="field-error" role="alert">{phoneErr}</p>
                ) : (
                  <p className="field-help">Masukkan angka saja setelah kode negara +62.</p>
                )}
              </div>
            </div>

            {profileMsg && (
              <p className="notice" role="status">{profileMsg}</p>
            )}

            <div className="form__actions">
              <button type="submit" className="btn btn--primary">Simpan Profil</button>
            </div>
          </form>
        </section>
      ) : (
        <section
          role="tabpanel"
          id="panel-password"
          aria-labelledby="tab-password"
          className="panel profile-card"
        >
          <header className="profile-card__head">
            <h2>Ubah Kata Sandi</h2>
            <p className="muted">Pastikan akun kamu menggunakan kata sandi yang kuat (minimal 10 karakter).</p>
          </header>

          <form className="form profile-form" onSubmit={submitPassword} noValidate>
            <div className="field">
              <label htmlFor="pw-current">
                Kata Sandi Lama <span className="req">*</span>
              </label>
              <div className="pw-input">
                <input
                  id="pw-current"
                  type={showPw.current ? "text" : "password"}
                  autoComplete="current-password"
                  aria-invalid={Boolean(currentErr)}
                  className={currentErr ? "input--error" : undefined}
                  value={pw.current}
                  onChange={(e) => setPw({ ...pw, current: e.target.value })}
                  onBlur={() => setPwTouched((t) => ({ ...t, current: true }))}
                />
                <button
                  type="button"
                  className="pw-input__toggle"
                  aria-label={showPw.current ? "Sembunyikan kata sandi lama" : "Tampilkan kata sandi lama"}
                  onClick={() => setShowPw((s) => ({ ...s, current: !s.current }))}
                >
                  {showPw.current ? <EyeOffIcon /> : <EyeIcon />}
                </button>
              </div>
              {currentErr && <p className="field-error" role="alert">{currentErr}</p>}
            </div>

            <div className="field">
              <label htmlFor="pw-next">
                Kata Sandi Baru <span className="req">*</span>
              </label>
              <div className="pw-input">
                <input
                  id="pw-next"
                  type={showPw.next ? "text" : "password"}
                  autoComplete="new-password"
                  aria-invalid={Boolean(nextErr)}
                  className={nextErr ? "input--error" : undefined}
                  value={pw.next}
                  onChange={(e) => setPw({ ...pw, next: e.target.value })}
                  onBlur={() => setPwTouched((t) => ({ ...t, next: true }))}
                />
                <button
                  type="button"
                  className="pw-input__toggle"
                  aria-label={showPw.next ? "Sembunyikan kata sandi baru" : "Tampilkan kata sandi baru"}
                  onClick={() => setShowPw((s) => ({ ...s, next: !s.next }))}
                >
                  {showPw.next ? <EyeOffIcon /> : <EyeIcon />}
                </button>
              </div>
              {nextErr && <p className="field-error" role="alert">{nextErr}</p>}
            </div>

            <div className="field">
              <label htmlFor="pw-confirm">
                Konfirmasi Kata Sandi Baru <span className="req">*</span>
              </label>
              <div className="pw-input">
                <input
                  id="pw-confirm"
                  type={showPw.confirm ? "text" : "password"}
                  autoComplete="new-password"
                  aria-invalid={Boolean(confirmErr)}
                  className={confirmErr ? "input--error" : undefined}
                  value={pw.confirm}
                  onChange={(e) => setPw({ ...pw, confirm: e.target.value })}
                  onBlur={() => setPwTouched((t) => ({ ...t, confirm: true }))}
                />
                <button
                  type="button"
                  className="pw-input__toggle"
                  aria-label={showPw.confirm ? "Sembunyikan konfirmasi kata sandi" : "Tampilkan konfirmasi kata sandi"}
                  onClick={() => setShowPw((s) => ({ ...s, confirm: !s.confirm }))}
                >
                  {showPw.confirm ? <EyeOffIcon /> : <EyeIcon />}
                </button>
              </div>
              {confirmErr && <p className="field-error" role="alert">{confirmErr}</p>}
            </div>

            {pwMsg && <p className="notice" role="status">{pwMsg}</p>}

            <div className="form__actions">
              <button type="submit" className="btn btn--primary">Ubah Kata Sandi</button>
            </div>
          </form>
        </section>
      )}
    </main>
  );
}
