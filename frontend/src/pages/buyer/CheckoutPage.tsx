import QRCode from "qrcode";
import { useCallback, useEffect, useState, type FormEvent } from "react";
import { Link, useParams } from "react-router-dom";
import { api, ApiError } from "../../api/client";
import type { Contact, Order, PaymentInstruction, PaymentMethod } from "../../api/types";
import { Countdown } from "../../components/Countdown";
import { Modal } from "../../components/ui/Modal";
import { PaymentLogo } from "../../components/PaymentLogo";
import {
  CheckIcon,
  ChevronRightIcon,
  CopyIcon,
  DownloadIcon,
  InfoIcon,
  TicketIcon,
  UserIcon,
} from "../../components/Icons";
import { formatRupiah, methodLabel, orderStatusLabel } from "../../lib/format";
import { useSession } from "../../lib/session";
import {
  normalizeIndonesianDigits,
  toBackendPhone,
  validateEmail,
  validateFullName,
  validatePhoneDigits,
} from "../../lib/validation";

const METHOD_GROUPS: { group: string; items: { id: PaymentMethod; tag: string; desc: string }[] }[] = [
  {
    group: "Pembayaran Instan",
    items: [{ id: "QRIS", tag: "Instan", desc: "Scan lewat GoPay, OVO, DANA, ShopeePay, atau m-banking" }],
  },
  {
    group: "Transfer Virtual Account",
    items: [
      { id: "BCA_VA", tag: "Virtual Account", desc: "Transfer lewat BCA Mobile, myBCA, atau ATM BCA. Minimal Rp10.000" },
      { id: "BNI_VA", tag: "Virtual Account", desc: "Transfer lewat wondr by BNI, BNI Mobile, atau ATM BNI" },
      { id: "BRI_VA", tag: "Virtual Account", desc: "Transfer lewat BRImo atau ATM BRI" },
      { id: "MANDIRI_VA", tag: "Virtual Account", desc: "Transfer lewat Livin' by Mandiri atau ATM Mandiri" },
    ],
  },
  {
    group: "E-Wallet",
    items: [{ id: "SHOPEEPAY", tag: "E-Wallet", desc: "Bayar langsung melalui aplikasi ShopeePay" }],
  },
];

function methodTag(method: PaymentMethod): string {
  for (const g of METHOD_GROUPS) {
    const found = g.items.find((i) => i.id === method);
    if (found) return found.tag;
  }
  return "Pembayaran";
}

/** ACT-10 s.d. ACT-23: hitung mundur, data pemesan, pemilih metode wrap, modal konfirmasi, instruksi bayar. */
export function CheckoutPage() {
  const { id = "" } = useParams();
  const { user } = useSession();

  const [order, setOrder] = useState<Order | null>(null);
  const [ins, setIns] = useState<PaymentInstruction | null>(null);
  const [qrDataUrl, setQrDataUrl] = useState("");

  const [contact, setContact] = useState<Contact>({ name: "", email: "", phone: "" });
  const [sameAsAccount, setSameAsAccount] = useState(false);
  const [touched, setTouched] = useState({ name: false, email: false, phone: false });
  const [phoneNonDigitHint, setPhoneNonDigitHint] = useState("");

  const [method, setMethod] = useState<PaymentMethod>("QRIS");
  const [methodModalOpen, setMethodModalOpen] = useState(false);

  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);
  const [checkingStatus, setCheckingStatus] = useState(false);
  const [statusNote, setStatusNote] = useState("");
  const [copiedVa, setCopiedVa] = useState(false);
  const [confirmOpen, setConfirmOpen] = useState(false);
  const [agreed, setAgreed] = useState(false);

  const refresh = useCallback(
    () => api.order(id).then(setOrder).catch(() => setError("Pesanan tidak ditemukan.")),
    [id],
  );

  const redirectToPayment = (raw: string) => {
    let target: URL;
    try {
      target = new URL(raw);
    } catch {
      setError("Tautan pembayaran tidak valid. Muat ulang halaman atau hubungi bantuan.");
      return;
    }
    const host = target.hostname.toLowerCase();
    const trustedHost = host === "xendit.co" || host.endsWith(".xendit.co") || host === "xen.to" || host.endsWith(".xen.to");
    if (target.protocol !== "https:" || target.username || target.password || !trustedHost) {
      setError("Tautan pembayaran tidak valid. Muat ulang halaman atau hubungi bantuan.");
      return;
    }
    window.location.assign(target.href);
  };

  useEffect(() => {
    refresh();
    api
      .payment(id)
      .then(setIns)
      .catch((err: unknown) => {
        if (err instanceof ApiError && err.status === 404) return;
        setError("Instruksi pembayaran tidak dapat dimuat. Muat ulang halaman untuk mencoba lagi.");
      });
  }, [id, refresh]);

  useEffect(() => {
    if (!ins?.qrString || ins.qrImageUrl) {
      setQrDataUrl("");
      return;
    }
    QRCode.toDataURL(ins.qrString, { margin: 2, width: 260, errorCorrectionLevel: "M" })
      .then(setQrDataUrl)
      .catch(() => setQrDataUrl(""));
  }, [ins?.qrString, ins?.qrImageUrl]);

  // Selama menunggu pembayaran, status dicek ulang tiap 5 detik (notifikasi datang lewat webhook).
  useEffect(() => {
    if (order?.status !== "AWAITING_PAYMENT") return;
    const t = setInterval(refresh, 5000);
    return () => clearInterval(t);
  }, [order?.status, refresh]);

  if (!order) return <main className="page"><p>{error || "Memuat…"}</p></main>;

  const nameError = touched.name ? validateFullName(contact.name) : "";
  const emailError = touched.email ? validateEmail(contact.email) : "";
  const phoneError = phoneNonDigitHint || (touched.phone ? validatePhoneDigits(contact.phone) : "");

  const toggleSameAsAccount = (checked: boolean) => {
    setSameAsAccount(checked);
    if (checked && user) {
      const userDigits = user.phone ? normalizeIndonesianDigits(user.phone) : contact.phone;
      setContact((cur) => ({ ...cur, name: user.name, email: user.email, phone: userDigits }));
      setTouched((t) => ({ ...t, name: true, email: true }));
    }
  };

  const handlePhoneChange = (raw: string) => {
    const hasNonDigit = /[^0-9]/.test(raw);
    const digits = raw.replace(/\D/g, "");
    setPhoneNonDigitHint(hasNonDigit ? "Nomor handphone hanya boleh berisi angka." : "");
    setContact((cur) => ({ ...cur, phone: digits }));
  };

  const openConfirmation = (e: FormEvent) => {
    e.preventDefault();
    setError("");
    setPhoneNonDigitHint("");
    setTouched({ name: true, email: true, phone: true });

    const nErr = validateFullName(contact.name);
    const eErr = validateEmail(contact.email);
    const pErr = validatePhoneDigits(contact.phone);
    if (nErr || eErr || pErr) {
      return;
    }

    setAgreed(false);
    setConfirmOpen(true);
  };

  const submit = async () => {
    if (!agreed) return;
    setBusy(true);
    setError("");
    try {
      const payloadContact: Contact = {
        name: contact.name.trim(),
        email: contact.email.trim(),
        phone: toBackendPhone(contact.phone),
      };
      // Bila pembayaran untuk order ini sedang dibuat dari tab lain, server
      // menjawab PAYMENT_IN_PROGRESS. Tunggu sebentar lalu minta lagi; server
      // mengembalikan instruksi yang sama tanpa membuat tagihan baru.
      let instruction: PaymentInstruction | null = null;
      for (let attempt = 0; ; attempt++) {
        try {
          instruction = await api.checkout(order.id, payloadContact, method);
          break;
        } catch (err) {
          if (!(err instanceof ApiError && err.body.error === "PAYMENT_IN_PROGRESS") || attempt >= 4) throw err;
          await new Promise((r) => setTimeout(r, 2000));
        }
      }
      setIns(instruction);
      setConfirmOpen(false);
      if (instruction.paymentUrl) redirectToPayment(instruction.paymentUrl);
    } catch (err) {
      setError(err instanceof ApiError ? err.body.message : "Gagal membuat pembayaran.");
      if (err instanceof ApiError && err.body.error === "HOLD_EXPIRED") refresh();
      setConfirmOpen(false);
    } finally {
      setBusy(false);
    }
  };

  const cancel = async () => {
    setBusy(true);
    setError("");
    try {
      await api.cancel(order.id);
      await refresh();
    } catch (err) {
      setError(err instanceof ApiError ? err.body.message : "Pesanan tidak dapat dibatalkan. Coba lagi.");
    } finally {
      setBusy(false);
    }
  };

  const manualCheckStatus = async () => {
    setCheckingStatus(true);
    setStatusNote("");
    try {
      const latest = await api.order(id);
      setOrder(latest);
      if (latest.status === "AWAITING_PAYMENT") {
        setStatusNote("Pembayaran belum diterima. Status diperbarui otomatis tiap 5 detik.");
      }
    } catch {
      setStatusNote("Gagal memeriksa status. Coba lagi.");
    } finally {
      setCheckingStatus(false);
    }
  };

  const copyVaNumber = async (va: string) => {
    try {
      await navigator.clipboard.writeText(va);
      setCopiedVa(true);
      setTimeout(() => setCopiedVa(false), 2000);
    } catch {
      setCopiedVa(false);
    }
  };

  const paymentUrl = ins?.paymentUrl;
  const qrSrc = ins?.qrImageUrl || qrDataUrl;
  const displayPhone = toBackendPhone(contact.phone);

  if (order.status === "PAID") {
    return (
      <main className="page page--narrow">
        <div className="result result--ok" role="status">
          <h1>Pembayaran berhasil</h1>
          <p>Order {order.code} lunas. E-ticket sudah terbit dan dikirim ke email serta WhatsApp kamu.</p>
          <Link className="btn btn--primary" to="/tickets">Lihat Transaksi &amp; Tiketku</Link>
        </div>
      </main>
    );
  }
  if (order.status !== "AWAITING_PAYMENT") {
    return (
      <main className="page page--narrow">
        <div className="result result--fail" role="status">
          <h1>Pesanan tidak berhasil</h1>
          <p>Status: {orderStatusLabel[order.status]}. Kursi atau kuota sudah dilepas.</p>
          {order.status === "NEEDS_REFUND" && <p>Pembayaranmu masuk setelah waktu habis. Admin akan memproses refund.</p>}
          {order.status === "REFUNDED" && <p>Pembayaranmu masuk setelah waktu habis, dan dananya sudah dikembalikan oleh admin.</p>}
          <div className="result__actions">
            <Link className="btn btn--outline" to="/transactions">Lihat transaksi</Link>
            <Link className="btn btn--outline" to="/events">Kembali ke daftar event</Link>
          </div>
        </div>
      </main>
    );
  }

  return (
    <main className="page page--wide checkout-page">
      <Countdown expiresAt={order.holdExpiresAt} serverTime={order.serverTime} onExpire={refresh} />

      {!ins ? (
        <div className="checkout">
          <div className="checkout__main">
            {user && (
              <section className="panel account-summary" aria-labelledby="account-data-title">
                <div className="account-summary__head">
                  <UserIcon width={20} height={20} />
                  <h2 id="account-data-title" className="panel__title">Data Akun</h2>
                </div>
                <p className="account-summary__notice" role="status">
                  <InfoIcon width={16} height={16} />
                  <span>Info e-ticket akan dikirimkan ke email tujuan yang kamu isi di formulir bawah.</span>
                </p>
                <dl className="account-summary__list">
                  <div>
                    <dt>Nama Lengkap</dt>
                    <dd>{user.name}</dd>
                  </div>
                  <div>
                    <dt>Email</dt>
                    <dd>{user.email}</dd>
                  </div>
                  <div>
                    <dt>No Handphone</dt>
                    <dd>{user.phone?.trim() || "-"}</dd>
                  </div>
                </dl>
                <p className="account-summary__edit">
                  Ingin mengubah data akun? <Link to="/profile">Ubah Profil</Link>
                </p>
              </section>
            )}

            <form id="checkout-form" className="panel form checkout-form" onSubmit={openConfirmation} noValidate>
              <div className="checkout-form__title">
                <TicketIcon width={20} height={20} />
                <h2 className="panel__title">Data Tiket</h2>
              </div>

              {user && (
                <label className="switch-field">
                  <input
                    type="checkbox"
                    checked={sameAsAccount}
                    onChange={(e) => toggleSameAsAccount(e.target.checked)}
                  />
                  <span className="switch-field__track" aria-hidden="true" />
                  <span className="switch-field__label">Samakan dengan data akun</span>
                </label>
              )}

              <div className="field">
                <label htmlFor="buyer-name">
                  Nama Lengkap <span className="req">*</span>{" "}
                  <span className="field__opt">(wajib diisi)</span>
                </label>
                <input
                  id="buyer-name"
                  required
                  maxLength={100}
                  autoComplete="name"
                  placeholder="Nama sesuai KTP / identitas"
                  aria-invalid={Boolean(nameError)}
                  className={nameError ? "input--error" : undefined}
                  value={contact.name}
                  onChange={(e) => {
                    setSameAsAccount(false);
                    setContact({ ...contact, name: e.target.value });
                  }}
                  onBlur={() => setTouched((t) => ({ ...t, name: true }))}
                />
                {nameError ? (
                  <p className="field-error" role="alert">{nameError}</p>
                ) : (
                  <p className="field-hint-warn">Nama sesuai KTP / Identitas lainnya.</p>
                )}
              </div>

              <div className="field">
                <label htmlFor="buyer-email">
                  Email <span className="req">*</span>{" "}
                  <span className="field__opt">(wajib diisi)</span>
                </label>
                <input
                  id="buyer-email"
                  required
                  type="email"
                  autoComplete="email"
                  placeholder="nama@gmail.com"
                  aria-invalid={Boolean(emailError)}
                  className={emailError ? "input--error" : undefined}
                  value={contact.email}
                  onChange={(e) => {
                    setSameAsAccount(false);
                    setContact({ ...contact, email: e.target.value });
                  }}
                  onBlur={() => setTouched((t) => ({ ...t, email: true }))}
                />
                {emailError ? (
                  <p className="field-error" role="alert">{emailError}</p>
                ) : (
                  <p className="field-help">Pastikan email aktif (contoh: nama@gmail.com) karena e-ticket dikirim ke email ini.</p>
                )}
              </div>

              <div className="field">
                <label htmlFor="buyer-phone">
                  No Handphone <span className="req">*</span>{" "}
                  <span className="field__opt">(wajib diisi)</span>
                </label>
                <div className={`phone-input${phoneError ? " is-error" : ""}`}>
                  <span className="phone-input__prefix" aria-hidden="true">ID +62</span>
                  <input
                    id="buyer-phone"
                    required
                    type="tel"
                    inputMode="numeric"
                    autoComplete="tel-national"
                    placeholder="81234567890"
                    aria-invalid={Boolean(phoneError)}
                    value={contact.phone}
                    onChange={(e) => handlePhoneChange(e.target.value)}
                    onBlur={() => {
                      setPhoneNonDigitHint("");
                      setTouched((t) => ({ ...t, phone: true }));
                    }}
                  />
                </div>
                {phoneError ? (
                  <p className="field-error" role="alert">{phoneError}</p>
                ) : (
                  <p className="field-help">Hanya angka, 8–13 digit setelah +62 (untuk notifikasi WhatsApp).</p>
                )}
              </div>

              {error && <p className="alert" role="alert">{error}</p>}
            </form>
          </div>

          <aside className="checkout__aside" aria-label="Metode pembayaran dan rincian pesanan">
            <section className="panel checkout-order-mini">
              <div className="checkout-order-mini__head">
                <span className="pill">{order.zoneType === "SEATED" ? "Kursi bernomor" : "Zona berdiri"}</span>
                <code>{order.code}</code>
              </div>
              <p className="checkout-order-mini__qty">
                <strong>{order.quantity} tiket</strong> dipilih untuk pesanan ini
              </p>
            </section>

            <section className="panel checkout-method-card" aria-labelledby="payment-method-heading">
              <h2 id="payment-method-heading" className="panel__title">Metode pembayaran</h2>
              <button
                type="button"
                className="payment-trigger"
                onClick={() => setMethodModalOpen(true)}
                aria-haspopup="dialog"
              >
                <span className="payment-trigger__main">
                  <span className="pay-logo-tile"><PaymentLogo method={method} decorative /></span>
                  <span className="payment-trigger__info">
                    <span className="payment-trigger__tag">{methodTag(method)}</span>
                    <strong>{methodLabel[method]}</strong>
                  </span>
                </span>
                <span className="payment-trigger__change">
                  <span>Ubah</span>
                  <ChevronRightIcon width={16} height={16} />
                </span>
              </button>
            </section>

            <section className="panel checkout__summary" aria-label="Rincian pembayaran">
              <h2 className="panel__title">Rincian pembayaran</h2>
              <dl className="summary">
                <dt>Subtotal ({order.quantity} tiket)</dt>
                <dd>{formatRupiah(order.subtotal)}</dd>
                <dt>Biaya layanan</dt>
                <dd>{formatRupiah(order.serviceFee)}</dd>
                <dt className="summary__total">Total</dt>
                <dd className="summary__total">{formatRupiah(order.total)}</dd>
              </dl>
            </section>

            <div className="panel checkout-actions-card">
              <button
                className="btn btn--outline btn--cancel"
                type="button"
                onClick={cancel}
                disabled={busy}
              >
                Batalkan
              </button>
              <button
                className="btn btn--primary"
                type="submit"
                form="checkout-form"
                disabled={busy}
              >
                {busy ? "Memproses…" : "Bayar sekarang"}
              </button>
            </div>
          </aside>
        </div>
      ) : (
        <div className="checkout">
          <div className="checkout__main">
            <section className="panel instruction" aria-labelledby="ins">
              <div className="instruction__head">
                <div>
                  <h1 id="ins" className="instruction__title">Selesaikan pembayaran</h1>
                  <p className="instruction__meta">
                    {methodLabel[ins.method]} · <strong>{formatRupiah(ins.amount)}</strong>
                  </p>
                </div>
                <span className="pill">Menunggu pembayaran</span>
              </div>

              {paymentUrl && (
                <button className="btn btn--primary" type="button" onClick={() => redirectToPayment(paymentUrl)}>
                  Buka halaman pembayaran aman
                </button>
              )}

              {ins.vaNumber && (
                <div className="va-box">
                  <div>
                    <span className="muted">Nomor Virtual Account {ins.bank || ""}</span>
                    <p className="va"><strong>{ins.vaNumber}</strong></p>
                  </div>
                  <button
                    type="button"
                    className="btn btn--outline btn--sm"
                    onClick={() => copyVaNumber(ins.vaNumber!)}
                  >
                    {copiedVa ? <CheckIcon width={16} height={16} /> : <CopyIcon width={16} height={16} />}
                    <span>{copiedVa ? "Tersalin" : "Salin"}</span>
                  </button>
                </div>
              )}

              {qrSrc && (
                <div className="qr-box">
                  <img className="qr" src={qrSrc} alt={`Kode QR ${methodLabel[ins.method]} untuk pembayaran`} />
                  <div className="qr-box__actions">
                    <a className="btn btn--outline btn--sm" href={qrSrc} download={`qris-${order.code}.png`}>
                      <DownloadIcon width={16} height={16} />
                      <span>Simpan QR</span>
                    </a>
                    <button
                      type="button"
                      className="btn btn--primary btn--sm"
                      onClick={manualCheckStatus}
                      disabled={checkingStatus}
                    >
                      {checkingStatus ? "Memeriksa…" : "Cek Status"}
                    </button>
                  </div>
                </div>
              )}

              {!qrSrc && (
                <div className="instruction__actions">
                  <button
                    type="button"
                    className="btn btn--outline btn--sm"
                    onClick={manualCheckStatus}
                    disabled={checkingStatus}
                  >
                    {checkingStatus ? "Memeriksa…" : "Cek Status"}
                  </button>
                </div>
              )}

              {statusNote && <p className="notice" role="status">{statusNote}</p>}

              <p className="muted">
                Status diperbarui otomatis tiap 5 detik. Jangan tutup halaman ini sampai pembayaran terkonfirmasi.
              </p>

              <details className="pay-guide" open={Boolean(qrSrc || ins.vaNumber)}>
                <summary>Cara Pembayaran</summary>
                {ins.method === "QRIS" ? (
                  <ol className="pay-guide__list">
                    <li>Buka aplikasi m-banking atau e-wallet yang mendukung QRIS.</li>
                    <li>Pilih menu <strong>Scan / Bayar QRIS</strong>, lalu arahkan kamera ke kode QR atau unggah gambar QR yang disimpan.</li>
                    <li>Pastikan nominal <strong>{formatRupiah(ins.amount)}</strong> sesuai, lalu konfirmasi pembayaran.</li>
                  </ol>
                ) : ins.method === "SHOPEEPAY" ? (
                  <ol className="pay-guide__list">
                    <li>Tekan <strong>Buka halaman pembayaran aman</strong> di ponsel yang terpasang aplikasi ShopeePay, atau scan kode QR dengan aplikasi ShopeePay.</li>
                    <li>Pastikan nominal <strong>{formatRupiah(ins.amount)}</strong> sesuai, lalu konfirmasi di aplikasi.</li>
                    <li>Kembali ke halaman ini. Status akan berubah sendiri setelah pembayaran diterima.</li>
                  </ol>
                ) : (
                  <ol className="pay-guide__list">
                    <li>Buka aplikasi mobile banking atau ATM bank terkait ({methodLabel[ins.method]}).</li>
                    <li>Pilih menu transfer ke <strong>Virtual Account</strong> dan masukkan nomor VA di atas.</li>
                    <li>Pastikan nominal <strong>{formatRupiah(ins.amount)}</strong> sesuai, lalu selesaikan pembayaran.</li>
                  </ol>
                )}
              </details>

              {!ins.paymentUrl && !ins.vaNumber && !ins.qrString && (
                <p className="alert" role="status">Instruksi pembayaran belum tersedia. Muat ulang halaman atau batalkan lalu pesan ulang.</p>
              )}
            </section>
          </div>

          <aside className="checkout__aside" aria-label="Rincian transaksi">
            <section className="panel checkout-order-mini">
              <div className="checkout-order-mini__head">
                <span className="pill">{methodLabel[ins.method]}</span>
                <code>{order.code}</code>
              </div>
              <p className="checkout-order-mini__qty">
                <strong>{order.quantity} tiket</strong> · {order.zoneType === "SEATED" ? "Kursi bernomor" : "Zona berdiri"}
              </p>
            </section>
            <section className="panel checkout__summary">
              <h2 className="panel__title">Rincian pembayaran</h2>
              <dl className="summary">
                <dt>Subtotal ({order.quantity} tiket)</dt>
                <dd>{formatRupiah(order.subtotal)}</dd>
                <dt>Biaya layanan</dt>
                <dd>{formatRupiah(order.serviceFee)}</dd>
                <dt className="summary__total">Total</dt>
                <dd className="summary__total">{formatRupiah(order.total)}</dd>
              </dl>
            </section>
          </aside>
        </div>
      )}

      {/* Modal pilih metode pembayaran */}
      <Modal
        open={methodModalOpen}
        onClose={() => setMethodModalOpen(false)}
        className="method-modal"
        eyebrow="Opsi pembayaran"
        title="Pilih Metode Pembayaran"
        closeLabel="Tutup pilihan metode pembayaran"
      >
          <div className="method-modal__groups" role="radiogroup" aria-label="Metode pembayaran tersedia">
            {METHOD_GROUPS.map((g) => (
              <div key={g.group} className="method-group">
                <h3>{g.group}</h3>
                <div className="method-group__items">
                  {g.items.map((item) => {
                    const active = method === item.id;
                    return (
                      <button
                        key={item.id}
                        type="button"
                        role="radio"
                        aria-checked={active}
                        className={`method-option${active ? " is-active" : ""}`}
                        onClick={() => {
                          setMethod(item.id);
                          setMethodModalOpen(false);
                        }}
                      >
                        <span className="pay-logo-tile"><PaymentLogo method={item.id} decorative /></span>
                        <span className="method-option__text">
                          <strong>{methodLabel[item.id]}</strong>
                          <span>{item.desc}</span>
                        </span>
                        <span className="method-option__check" aria-hidden="true">
                          {active && <CheckIcon width={16} height={16} />}
                        </span>
                      </button>
                    );
                  })}
                </div>
              </div>
            ))}
          </div>
      </Modal>

      {/* Modal konfirmasi sebelum membuat instruksi bayar */}
      <Modal
        open={confirmOpen}
        onClose={() => setConfirmOpen(false)}
        busy={busy}
        eyebrow="Periksa sebelum membayar"
        title="Pastikan Data Kamu Sudah Benar"
        description="Sebelum melanjutkan pembayaran, pastikan seluruh data yang kamu isi sudah sesuai dan benar."
        closeLabel="Tutup konfirmasi"
        footer={
          <>
            <button className="btn btn--outline" type="button" onClick={() => setConfirmOpen(false)} disabled={busy}>
              Periksa Ulang
            </button>
            <button className="btn btn--primary" type="button" onClick={submit} disabled={!agreed || busy}>
              {busy ? "Menyiapkan pembayaran…" : "Lanjutkan Pembayaran"}
            </button>
          </>
        }
      >
          <ul className="checkout-modal__checklist">
            <li><strong>Email aktif</strong> dan dapat menerima pesan untuk pengiriman e-ticket QR.</li>
            <li><strong>Data tidak dapat diubah</strong> setelah pembayaran dibuat, termasuk kontak dan metode pembayaran.</li>
          </ul>
          <dl className="checkout-modal__details">
            <dt>Nama</dt><dd>{contact.name.trim()}</dd>
            <dt>Email tiket</dt><dd>{contact.email.trim()}</dd>
            <dt>WhatsApp</dt><dd>{displayPhone}</dd>
            <dt>Metode</dt><dd>{methodLabel[method]}</dd>
            <dt>Total</dt><dd className="checkout-modal__total">{formatRupiah(order.total)}</dd>
          </dl>
          <label className="check checkout-modal__agree">
            <input
              type="checkbox"
              checked={agreed}
              onChange={(e) => setAgreed(e.target.checked)}
              disabled={busy}
            />
            <span>
              Saya telah membaca dan menyetujui{" "}
              <Link to="/syarat-ketentuan" target="_blank" rel="noopener noreferrer">Syarat dan Ketentuan</Link>,{" "}
              <Link to="/kebijakan-privasi" target="_blank" rel="noopener noreferrer">Kebijakan Privasi</Link>, serta{" "}
              <Link to="/pengembalian-dana" target="_blank" rel="noopener noreferrer">Kebijakan Pengembalian Dana</Link>{" "}
              yang berlaku di ZTix.
            </span>
          </label>
          {error && <p className="alert" role="alert">{error}</p>}
      </Modal>
    </main>
  );
}
