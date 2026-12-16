import { useId, type ReactNode } from "react";
import { CloseIcon } from "../Icons";
import { Dialog } from "./Dialog";

export interface ModalProps {
  open: boolean;
  onClose: () => void;
  title: ReactNode;
  /** Label kecil di atas judul. Hanya dipertahankan untuk modal lama; modal baru tidak memakainya. */
  eyebrow?: string;
  description?: ReactNode;
  /** Label aksesibel tombol tutup, misalnya "Tutup pilihan metode pembayaran". */
  closeLabel?: string;
  /** true saat permintaan sedang berjalan: tombol tutup, Escape, dan klik latar dinonaktifkan. */
  busy?: boolean;
  /** Tombol aksi di bagian bawah, rata kanan. */
  footer?: ReactNode;
  /** Kelas tambahan, misalnya "method-modal" atau "share-modal". */
  className?: string;
  children?: ReactNode;
}

/** Modal standar ZTix: judul, tombol tutup, isi, dan aksi. Gaya mengikuti .checkout-modal. */
export function Modal({ open, onClose, title, eyebrow, description, closeLabel = "Tutup", busy = false, footer, className, children }: ModalProps) {
  const titleId = useId();
  const descId = useId();

  return (
    <Dialog
      open={open}
      onClose={onClose}
      dismissible={!busy}
      className={`checkout-modal${className ? ` ${className}` : ""}`}
      aria-labelledby={titleId}
      aria-describedby={description ? descId : undefined}
      aria-busy={busy || undefined}
    >
      <div className="checkout-modal__content">
        <div className="checkout-modal__header">
          <div>
            {eyebrow && <p className="eyebrow">{eyebrow}</p>}
            <h2 id={titleId}>{title}</h2>
          </div>
          <button type="button" className="checkout-modal__close" aria-label={closeLabel} onClick={onClose} disabled={busy}>
            <CloseIcon width={18} height={18} />
          </button>
        </div>
        {description && <p id={descId} className="muted modal__description">{description}</p>}
        {children}
        {footer && <div className="checkout-modal__actions">{footer}</div>}
      </div>
    </Dialog>
  );
}
