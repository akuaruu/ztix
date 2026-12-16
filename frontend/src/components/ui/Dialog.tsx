import { useEffect, useRef, type HTMLAttributes, type ReactNode } from "react";

export interface DialogProps extends Omit<HTMLAttributes<HTMLDialogElement>, "onClose" | "open"> {
  open: boolean;
  onClose: () => void;
  /** false saat proses sedang berjalan: Escape dan klik latar tidak menutup. */
  dismissible?: boolean;
  children: ReactNode;
}

/**
 * Primitive modal berbasis <dialog> bawaan browser. Fokus terkunci di dalam,
 * latar tidak bisa diklik, dan Escape ditangani browser, sehingga tidak perlu
 * library tambahan. Semua modal ZTix dibangun di atas komponen ini.
 */
export function Dialog({ open, onClose, dismissible = true, children, className, ...rest }: DialogProps) {
  const ref = useRef<HTMLDialogElement>(null);
  const closeRef = useRef(onClose);
  closeRef.current = onClose;

  useEffect(() => {
    const dialog = ref.current;
    if (!dialog) return;
    if (open && !dialog.open) dialog.showModal();
    if (!open && dialog.open) dialog.close();
  }, [open]);

  // Tutup bila komponen dilepas saat masih terbuka, agar halaman tidak terkunci.
  useEffect(() => () => ref.current?.close(), []);

  return (
    <dialog
      ref={ref}
      className={className}
      {...rest}
      onCancel={(e) => {
        e.preventDefault();
        if (dismissible) closeRef.current();
      }}
      onClick={(e) => {
        if (e.target === e.currentTarget && dismissible) closeRef.current();
      }}
    >
      {children}
    </dialog>
  );
}
