import { RefreshIcon } from "../Icons";

const time = new Intl.DateTimeFormat("id-ID", { hour: "2-digit", minute: "2-digit", second: "2-digit" });

interface LiveStatusProps {
  lastUpdated: Date | null;
  /** Jeda pembaruan otomatis dalam detik, ditampilkan agar pengguna tahu data bergerak sendiri. */
  everySeconds: number | null;
  failing?: boolean;
  onRefresh: () => void;
}

/** Penanda pembaruan otomatis dan tombol muat ulang untuk daftar yang diperbarui berkala. */
export function LiveStatus({ lastUpdated, everySeconds, failing, onRefresh }: LiveStatusProps) {
  return (
    <div className={`live-status${failing ? " live-status--failing" : ""}`}>
      <span className="live-status__dot" aria-hidden="true" />
      <span>
        {failing
          ? "Koneksi terputus, mencoba lagi"
          : everySeconds
            ? `Diperbarui otomatis tiap ${everySeconds} detik`
            : "Pembaruan otomatis berhenti"}
        {lastUpdated && <span className="live-status__time"> · terakhir {time.format(lastUpdated)}</span>}
      </span>
      <button type="button" className="btn btn--outline btn--sm" onClick={onRefresh}>
        <RefreshIcon width={16} height={16} />
        Muat ulang
      </button>
    </div>
  );
}
