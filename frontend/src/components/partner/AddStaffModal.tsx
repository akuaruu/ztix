import { useEffect, useState, type ChangeEvent, type FormEvent } from "react";
import { api, ApiError } from "../../api/client";
import { errorText, isMissingEndpoint } from "../../lib/errors";
import { Modal } from "../ui/Modal";
import { PasswordInput } from "../ui/PasswordInput";

type Mode = "create" | "assign";

interface Props {
  open: boolean;
  eventId: string;
  onClose: () => void;
  /** Dipanggil setelah berhasil, dengan pesan untuk ditampilkan di halaman. */
  onDone: (message: string) => void;
}

const empty = { name: "", email: "", password: "", confirm: "" };

/**
 * Tambah petugas check-in untuk satu event. Dua cara: membuat akun baru yang
 * hanya bisa memakai halaman check-in, atau menugaskan akun petugas yang sudah ada.
 */
export function AddStaffModal({ open, eventId, onClose, onDone }: Props) {
  const [mode, setMode] = useState<Mode>("create");
  const [f, setF] = useState(empty);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const [emailTaken, setEmailTaken] = useState(false);

  useEffect(() => {
    if (!open) return;
    setMode("create");
    setF(empty);
    setError("");
    setEmailTaken(false);
  }, [open]);

  const switchMode = (next: Mode) => {
    setMode(next);
    setError("");
    setEmailTaken(false);
  };

  const submit = async (e: FormEvent) => {
    e.preventDefault();
    setError("");
    setEmailTaken(false);
    if (mode === "create" && f.password !== f.confirm) {
      setError("Konfirmasi kata sandi belum sama.");
      return;
    }
    setBusy(true);
    try {
      if (mode === "create") {
        await api.organizer.createStaff(eventId, { name: f.name.trim(), email: f.email.trim(), password: f.password });
        onDone(`Akun petugas ${f.email.trim()} dibuat. Sampaikan email dan kata sandinya langsung ke petugas, jangan lewat grup.`);
      } else {
        await api.organizer.addStaff(eventId, f.email.trim());
        onDone(`${f.email.trim()} ditugaskan sebagai petugas check-in.`);
      }
      onClose();
    } catch (err) {
      const code = err instanceof ApiError ? err.body?.error : undefined;
      if (isMissingEndpoint(err)) setError("Pembuatan akun petugas belum tersedia di server. Untuk sementara, tugaskan akun petugas yang sudah ada.");
      else if (mode === "assign" && err instanceof ApiError && err.status === 404)
        setError("Akun petugas dengan email itu tidak ditemukan.");
      else if (code === "EMAIL_TAKEN") {
        setError("Email ini sudah dipakai akun lain. Bila itu akun petugas, tugaskan lewat pilihan Akun yang sudah ada.");
        setEmailTaken(true);
      } else if (code === "RATE_LIMITED")
        setError("Terlalu banyak akun petugas dibuat dalam satu jam. Coba lagi nanti, atau tugaskan akun yang sudah ada.");
      else if (code === "INVALID_INPUT")
        setError("Periksa lagi nama, email, dan kata sandi. Kata sandi minimal 10 karakter.");
      else setError(errorText(err, "Gagal menambah petugas."));
    } finally {
      setBusy(false);
    }
  };

  const set = (k: keyof typeof f) => (e: ChangeEvent<HTMLInputElement>) => setF({ ...f, [k]: e.target.value });

  return (
    <Modal
      open={open}
      onClose={onClose}
      title="Tambah petugas check-in"
      description="Petugas hanya bisa membuka halaman pemindai tiket untuk event ini. Mereka tidak bisa melihat penjualan atau data pembeli."
      closeLabel="Tutup tambah petugas"
      busy={busy}
      className="staff-modal"
    >
      <div className="segmented" role="radiogroup" aria-label="Cara menambah petugas">
        <button type="button" role="radio" aria-checked={mode === "create"} className={mode === "create" ? "is-active" : undefined} onClick={() => switchMode("create")} disabled={busy}>
          Buat akun baru
        </button>
        <button type="button" role="radio" aria-checked={mode === "assign"} className={mode === "assign" ? "is-active" : undefined} onClick={() => switchMode("assign")} disabled={busy}>
          Akun yang sudah ada
        </button>
      </div>

      <form className="form" onSubmit={submit}>
        {mode === "create" && (
          <label>Nama petugas<input required maxLength={100} autoComplete="off" value={f.name} onChange={set("name")} /></label>
        )}
        <label>Email petugas<input required type="email" autoComplete="off" spellCheck={false} value={f.email} onChange={set("email")} /></label>
        {mode === "create" && (
          <>
            <label>
              Kata sandi awal
              <PasswordInput label="kata sandi awal" required minLength={10} autoComplete="new-password" value={f.password} onChange={set("password")} />
              <span className="field-help">Minimal 10 karakter. Sampaikan langsung ke petugas yang bersangkutan.</span>
            </label>
            <label>
              Konfirmasi kata sandi
              <PasswordInput label="konfirmasi kata sandi" required minLength={10} autoComplete="new-password" value={f.confirm} onChange={set("confirm")} />
            </label>
          </>
        )}
        {error && (
          <div className="alert" role="alert">
            <p>{error}</p>
            {emailTaken && (
              <button type="button" className="btn btn--outline btn--sm" onClick={() => switchMode("assign")}>
                Tugaskan akun yang sudah ada
              </button>
            )}
          </div>
        )}
        <div className="checkout-modal__actions">
          <button type="button" className="btn btn--outline" onClick={onClose} disabled={busy}>Batal</button>
          <button className="btn btn--primary" disabled={busy}>
            {busy ? "Menyimpan…" : mode === "create" ? "Buat akun petugas" : "Tugaskan petugas"}
          </button>
        </div>
      </form>
    </Modal>
  );
}
