import type { ReactNode } from "react";

/** Keadaan kosong yang menjelaskan langkah berikutnya, bukan sekadar "tidak ada data". */
export function EmptyState({ title, children, action }: { title: string; children?: ReactNode; action?: ReactNode }) {
  return (
    <div className="empty">
      <p className="empty__title">{title}</p>
      {children && <p>{children}</p>}
      {action}
    </div>
  );
}

/** Endpoint belum tersedia di backend. Teks sengaja umum karena dibaca pengguna. */
export function UnavailableState({ what }: { what: string }) {
  return (
    <div className="empty" role="status">
      <p className="empty__title">{what} belum tersedia</p>
      <p>Fitur ini sedang disiapkan di server. Coba lagi nanti atau hubungi tim ZTix.</p>
    </div>
  );
}

/** Kerangka baris saat memuat, agar tata letak tidak melompat. */
export function SkeletonRows({ rows = 3, label = "Memuat data" }: { rows?: number; label?: string }) {
  return (
    <div className="skeleton-rows" role="status" aria-label={label}>
      {Array.from({ length: rows }, (_, i) => (
        <div key={i} className="skeleton-row">
          <span className="skeleton-line" />
          <span className="skeleton-line skeleton-line--short" />
        </div>
      ))}
    </div>
  );
}

export function PageHeader({ title, description, actions }: { title: ReactNode; description?: ReactNode; actions?: ReactNode }) {
  return (
    <div className="page-head">
      <div>
        <h1>{title}</h1>
        {description && <p className="muted">{description}</p>}
      </div>
      {actions && <div className="page-head__actions">{actions}</div>}
    </div>
  );
}
