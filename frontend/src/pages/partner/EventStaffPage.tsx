import { useCallback, useState } from "react";
import { api } from "../../api/client";
import type { StaffMember } from "../../api/types";
import { CheckIcon, CopyIcon, PlusIcon } from "../../components/Icons";
import { AddStaffModal } from "../../components/partner/AddStaffModal";
import { ConfirmModal } from "../../components/ui/ConfirmModal";
import { LiveStatus } from "../../components/ui/LiveStatus";
import { EmptyState, SkeletonRows } from "../../components/ui/States";
import { usePolling } from "../../hooks/usePolling";
import { errorText } from "../../lib/errors";
import { formatDateTime } from "../../lib/format";
import { usePartnerEvent } from "./EventLayout";

/** Jumlah pindaian per petugas ikut bergerak selama event berlangsung (UC-17, UC-19). */
const INTERVAL = 10_000;

/** Tab Petugas: akun petugas check-in untuk event ini (US-08). */
export function EventStaffPage() {
  const { event } = usePartnerEvent();
  const fetcher = useCallback(() => api.organizer.staff(event.id), [event.id]);
  const poll = usePolling(fetcher, { interval: INTERVAL, keepPrevious: true });
  const listMissing = poll.missing;
  const staff: StaffMember[] | null = poll.data ?? (poll.loading ? null : []);
  const error = poll.error && !listMissing && !poll.data ? errorText(poll.error, "Daftar petugas tidak dapat dimuat.") : "";
  const load = poll.refresh;
  const [msg, setMsg] = useState("");
  const [adding, setAdding] = useState(false);
  const [removing, setRemoving] = useState<StaffMember | null>(null);
  const [copied, setCopied] = useState(false);
  const loginUrl = `${window.location.origin}/checkin/login`;

  const copyLogin = async () => {
    try {
      await navigator.clipboard.writeText(loginUrl);
      setCopied(true);
      setTimeout(() => setCopied(false), 2000);
    } catch {
      setCopied(false);
    }
  };

  return (
    <div className="partner-stack">
      <div className="section-head">
        <div>
          <h2 className="section-title">Petugas check-in</h2>
          <p className="muted">Petugas memindai e-ticket di pintu masuk. Akun petugas tidak bisa membeli tiket atau melihat penjualan.</p>
        </div>
        <button type="button" className="btn btn--primary" onClick={() => setAdding(true)}><PlusIcon /> Tambah petugas</button>
      </div>

      <div className="login-share">
        <div>
          <span className="muted">Halaman masuk petugas</span>
          <code>{loginUrl}</code>
        </div>
        <button type="button" className="btn btn--outline btn--sm" onClick={copyLogin}>
          {copied ? <CheckIcon width={16} height={16} /> : <CopyIcon width={16} height={16} />}
          {copied ? "Tersalin" : "Salin tautan"}
        </button>
      </div>

      {msg && <p className="notice" role="status">{msg}</p>}
      {!listMissing && poll.data && (
        <LiveStatus lastUpdated={poll.lastUpdated} everySeconds={INTERVAL / 1000} failing={Boolean(poll.error)} onRefresh={poll.refresh} />
      )}
      {error && <p className="alert" role="alert">{error}</p>}

      {!staff ? (
        <SkeletonRows label="Memuat petugas" />
      ) : listMissing ? (
        <EmptyState title="Daftar petugas belum tersedia">
          Server belum menyediakan daftar petugas. Kamu tetap bisa menugaskan akun petugas lewat tombol Tambah petugas.
        </EmptyState>
      ) : staff.length === 0 ? (
        <EmptyState title="Belum ada petugas" action={<button type="button" className="btn btn--outline" onClick={() => setAdding(true)}>Tambah petugas pertama</button>}>
          Buat akun untuk setiap petugas pintu, agar setiap pemindaian tercatat atas nama petugasnya.
        </EmptyState>
      ) : (
        <div className="table-wrap">
          <table className="table">
            <thead>
              <tr><th>Petugas</th><th className="num">Tiket dipindai</th><th>Pindaian terakhir</th><th>Ditugaskan</th><th><span className="visually-hidden">Aksi</span></th></tr>
            </thead>
            <tbody>
              {staff.map((s) => (
                <tr key={s.id}>
                  <td><span className="table__primary">{s.name}</span><span className="muted table__sub">{s.email}</span></td>
                  <td className="num">{s.scanCount}</td>
                  <td>{s.lastScanAt ? formatDateTime(s.lastScanAt) : <span className="muted">Belum pernah</span>}</td>
                  <td>{formatDateTime(s.assignedAt)}</td>
                  <td>
                    <button type="button" className="btn btn--outline btn--sm btn--danger-text" onClick={() => setRemoving(s)}>
                      Cabut akses<span className="visually-hidden"> {s.name}</span>
                    </button>
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      )}

      <AddStaffModal
        open={adding}
        eventId={event.id}
        onClose={() => setAdding(false)}
        onDone={(m) => {
          setMsg(m);
          load();
        }}
      />
      <ConfirmModal
        open={removing !== null}
        onClose={() => setRemoving(null)}
        title="Cabut akses petugas?"
        description={removing ? `${removing.name} tidak bisa lagi memindai tiket untuk event ini. Riwayat pindaiannya tetap tersimpan.` : ""}
        confirmLabel="Cabut akses"
        busyLabel="Mencabut…"
        tone="danger"
        onConfirm={async () => {
          if (!removing) return;
          await api.organizer.removeStaff(event.id, removing.id);
          setMsg(`Akses ${removing.name} dicabut.`);
          load();
        }}
      />
    </div>
  );
}
