import { useState, type ReactNode } from "react";
import { errorText } from "../../lib/errors";
import { Modal } from "./Modal";

interface ConfirmModalProps {
  open: boolean;
  onClose: () => void;
  title: string;
  description: ReactNode;
  confirmLabel: string;
  /** Label saat proses berjalan, misalnya "Menghapus…". */
  busyLabel?: string;
  /** "danger" untuk aksi yang menghapus atau tidak bisa dibatalkan. */
  tone?: "default" | "danger";
  onConfirm: () => Promise<void>;
}

/** Konfirmasi untuk aksi yang mengubah data penting. Error ditampilkan di dalam modal. */
export function ConfirmModal({ open, onClose, title, description, confirmLabel, busyLabel = "Memproses…", tone = "default", onConfirm }: ConfirmModalProps) {
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");

  const close = () => {
    if (busy) return;
    setError("");
    onClose();
  };

  const confirm = async () => {
    setBusy(true);
    setError("");
    try {
      await onConfirm();
      onClose();
    } catch (err) {
      setError(errorText(err, "Aksi gagal. Coba lagi."));
    } finally {
      setBusy(false);
    }
  };

  return (
    <Modal
      open={open}
      onClose={close}
      title={title}
      description={description}
      busy={busy}
      footer={
        <>
          <button type="button" className="btn btn--outline" onClick={close} disabled={busy}>Batal</button>
          <button type="button" className={`btn ${tone === "danger" ? "btn--danger" : "btn--primary"}`} onClick={confirm} disabled={busy}>
            {busy ? busyLabel : confirmLabel}
          </button>
        </>
      }
    >
      {error && <p className="alert" role="alert">{error}</p>}
    </Modal>
  );
}
