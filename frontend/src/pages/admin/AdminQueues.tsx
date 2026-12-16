import { useCallback, useEffect, useState, type FormEvent } from "react";
import { api, ApiError } from "../../api/client";
import type { AdminEvent, AdminOrganizer, RefundOrder, RefundStatus } from "../../api/types";
import { ConfirmModal } from "../../components/ui/ConfirmModal";
import { Modal } from "../../components/ui/Modal";
import { EmptyState, SkeletonRows } from "../../components/ui/States";
import { errorText } from "../../lib/errors";
import { formatDateTime, formatRupiah } from "../../lib/format";

// Tiga antrean kerja admin (FR-02, US-10, US-11, US-12). Setiap keputusan
// tercatat di audit log oleh backend.

export function AdminOrganizersPage() {
  const [list, setList] = useState<AdminOrganizer[] | null>(null);
  const [error, setError] = useState("");
  const [busyId, setBusyId] = useState("");
  const load = useCallback(() => api.admin.organizers(false).then(setList).catch((e) => setError(errorText(e, "Gagal memuat."))), []);
  useEffect(() => { load(); }, [load]);

  const verify = async (o: AdminOrganizer) => {
    setError("");
    setBusyId(o.id);
    try {
      await api.admin.verifyOrganizer(o.id);
      await load();
    } catch (e) {
      setError(errorText(e, "Gagal memverifikasi."));
    } finally {
      setBusyId("");
    }
  };

  if (!list) return error ? <p className="alert" role="alert">{error}</p> : <SkeletonRows />;
  return (
    <section className="partner-stack" aria-label="Verifikasi penyelenggara">
      {error && <p className="alert" role="alert">{error}</p>}
      {list.length === 0 ? (
        <EmptyState title="Tidak ada penyelenggara yang menunggu verifikasi" />
      ) : (
        <div className="table-wrap">
          <table className="table">
            <thead><tr><th>Nama</th><th>Kontak</th><th>Mendaftar</th><th><span className="visually-hidden">Aksi</span></th></tr></thead>
            <tbody>
              {list.map((o) => (
                <tr key={o.id}>
                  <td><span className="table__primary">{o.name}</span>{o.organizationName && <span className="muted table__sub">{o.organizationName}</span>}</td>
                  <td>{o.email}<span className="muted table__sub">{o.phone || "nomor belum diisi"}</span></td>
                  <td>{formatDateTime(o.createdAt)}</td>
                  <td>
                    <button className="btn btn--primary btn--sm" onClick={() => verify(o)} disabled={busyId === o.id}>
                      {busyId === o.id ? "Memverifikasi…" : "Verifikasi"}<span className="visually-hidden"> {o.name}</span>
                    </button>
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      )}
      <p className="muted">Pemeriksaan dokumen penyelenggara (KTP, NPWP, atau akta) dilakukan di luar sistem pada rilis pertama.</p>
    </section>
  );
}

export function AdminEventsPage() {
  const [list, setList] = useState<AdminEvent[] | null>(null);
  const [error, setError] = useState("");
  const [busyId, setBusyId] = useState("");
  const [returning, setReturning] = useState<AdminEvent | null>(null);
  const load = useCallback(() => api.admin.events("PENDING_REVIEW").then(setList).catch((e) => setError(errorText(e, "Gagal memuat."))), []);
  useEffect(() => { load(); }, [load]);

  const approve = async (ev: AdminEvent) => {
    setError("");
    setBusyId(ev.id);
    try {
      await api.admin.reviewEvent(ev.id, true);
      await load();
    } catch (e) {
      setError(errorText(e, "Gagal menyimpan keputusan."));
    } finally {
      setBusyId("");
    }
  };

  if (!list) return error ? <p className="alert" role="alert">{error}</p> : <SkeletonRows />;
  return (
    <section className="partner-stack" aria-label="Review event">
      {error && <p className="alert" role="alert">{error}</p>}
      {list.length === 0 ? (
        <EmptyState title="Tidak ada event yang menunggu review" />
      ) : (
        <div className="table-wrap">
          <table className="table">
            <thead><tr><th>Event</th><th>Penyelenggara</th><th>Penjualan dibuka</th><th className="num">Zona</th><th><span className="visually-hidden">Aksi</span></th></tr></thead>
            <tbody>
              {list.map((ev) => (
                <tr key={ev.id}>
                  <td><span className="table__primary">{ev.title}</span><span className="muted table__sub">{ev.venueName} · {formatDateTime(ev.startAt)}</span></td>
                  <td>{ev.organizerName}</td>
                  <td>{formatDateTime(ev.salesStart)}</td>
                  <td className="num">{ev.zoneCount}</td>
                  <td className="table__actions">
                    <button className="btn btn--primary btn--sm" onClick={() => approve(ev)} disabled={busyId === ev.id}>
                      {busyId === ev.id ? "Menyimpan…" : "Setujui"}<span className="visually-hidden"> {ev.title}</span>
                    </button>
                    <button className="btn btn--outline btn--sm" onClick={() => setReturning(ev)} disabled={busyId === ev.id}>
                      Kembalikan ke draft<span className="visually-hidden"> {ev.title}</span>
                    </button>
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      )}
      <ConfirmModal
        open={returning !== null}
        onClose={() => setReturning(null)}
        title="Kembalikan event ke Draft?"
        description={returning ? `"${returning.title}" tidak tampil ke publik dan penyelenggara perlu mengajukan ulang setelah memperbaikinya.` : ""}
        confirmLabel="Kembalikan ke draft"
        busyLabel="Menyimpan…"
        onConfirm={async () => {
          if (!returning) return;
          await api.admin.reviewEvent(returning.id, false);
          await load();
        }}
      />
    </section>
  );
}

/**
 * Order perlu refund (US-12, T1, W-03). Dana dikembalikan admin lewat dashboard
 * Xendit, lalu dicatat di sini dengan nomor referensinya. Halaman ini tidak
 * memindahkan uang.
 */
export function AdminRefundsPage() {
  const [tab, setTab] = useState<RefundStatus>("NEEDS_REFUND");
  const [list, setList] = useState<RefundOrder[] | null>(null);
  const [error, setError] = useState("");
  const [notice, setNotice] = useState("");
  const [marking, setMarking] = useState<RefundOrder | null>(null);

  const load = useCallback((status: RefundStatus) => {
    setList(null);
    setError("");
    return api.admin.refundOrders(status).then(setList).catch((e) => setError(errorText(e, "Gagal memuat.")));
  }, []);
  useEffect(() => { load(tab); }, [load, tab]);

  const switchTab = (next: RefundStatus) => {
    setNotice("");
    setTab(next);
  };

  return (
    <section className="partner-stack" aria-label="Refund order">
      <p className="notice">
        Order Perlu Refund sudah dibayar, tetapi kursi atau kuotanya sudah diambil order lain karena pembayaran masuk setelah waktu tahan habis.
        Kembalikan dananya lewat dashboard Xendit (W-03), lalu tandai di sini dengan nomor referensi refund dari Xendit.
      </p>
      <div className="segmented" role="radiogroup" aria-label="Status refund">
        <button type="button" role="radio" aria-checked={tab === "NEEDS_REFUND"} className={tab === "NEEDS_REFUND" ? "is-active" : undefined} onClick={() => switchTab("NEEDS_REFUND")}>
          Perlu refund
        </button>
        <button type="button" role="radio" aria-checked={tab === "REFUNDED"} className={tab === "REFUNDED" ? "is-active" : undefined} onClick={() => switchTab("REFUNDED")}>
          Sudah direfund
        </button>
      </div>
      {notice && <p className="notice" role="status">{notice}</p>}
      {error && <p className="alert" role="alert">{error}</p>}
      {!list ? (
        !error && <SkeletonRows />
      ) : list.length === 0 ? (
        <EmptyState title={tab === "NEEDS_REFUND" ? "Tidak ada order yang perlu refund" : "Belum ada order yang ditandai sudah direfund"} />
      ) : (
        <div className="table-wrap">
          <table className="table">
            <thead>
              <tr>
                <th>Order</th><th>Event</th><th>Pembeli</th><th className="num">Total</th><th>Referensi gateway</th>
                {tab === "NEEDS_REFUND" ? <th><span className="visually-hidden">Aksi</span></th> : <th>Refund</th>}
              </tr>
            </thead>
            <tbody>
              {list.map((o) => (
                <tr key={o.id}>
                  <td><span className="mono table__primary">{o.code}</span><span className="muted table__sub">{o.paidAt ? `dibayar ${formatDateTime(o.paidAt)}` : "waktu bayar tidak tercatat"}</span></td>
                  <td>{o.eventTitle}<span className="muted table__sub">{o.zoneName}</span></td>
                  <td>{o.buyerName}<span className="muted table__sub">{o.buyerEmail} · {o.buyerPhone}</span></td>
                  <td className="num">{formatRupiah(o.total)}</td>
                  <td><code>{o.gatewayRef || "-"}</code></td>
                  {tab === "NEEDS_REFUND" ? (
                    <td>
                      <button className="btn btn--primary btn--sm" onClick={() => setMarking(o)}>
                        Tandai sudah direfund<span className="visually-hidden"> {o.code}</span>
                      </button>
                    </td>
                  ) : (
                    <td>
                      <code>{o.refundRef}</code>
                      {o.refundedAt && <span className="muted table__sub">{formatDateTime(o.refundedAt)}</span>}
                    </td>
                  )}
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      )}
      <MarkRefundedModal
        order={marking}
        onClose={() => setMarking(null)}
        onDone={async (o) => {
          setNotice(`Order ${o.code} tercatat sudah direfund.`);
          await load(tab);
        }}
      />
    </section>
  );
}

/** Formulir nomor referensi refund. Aksi ini tidak bisa dibatalkan dari aplikasi. */
function MarkRefundedModal({ order, onClose, onDone }: { order: RefundOrder | null; onClose: () => void; onDone: (o: RefundOrder) => Promise<void> }) {
  const [reference, setReference] = useState("");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");

  useEffect(() => {
    if (!order) return;
    setReference("");
    setError("");
  }, [order]);

  const submit = async (e: FormEvent) => {
    e.preventDefault();
    if (!order) return;
    const ref = reference.trim();
    if (ref.length < 3) {
      setError("Isi nomor referensi refund dari dashboard Xendit, minimal 3 karakter.");
      return;
    }
    setBusy(true);
    setError("");
    try {
      await api.admin.markRefunded(order.id, ref);
      onClose();
      await onDone(order);
    } catch (err) {
      const code = err instanceof ApiError ? err.body?.error : undefined;
      if (code === "INVALID_STATE") setError("Order ini sudah tidak berstatus Perlu Refund. Muat ulang halaman untuk melihat status terbaru.");
      else setError(errorText(err, "Gagal menyimpan. Coba lagi."));
    } finally {
      setBusy(false);
    }
  };

  return (
    <Modal
      open={order !== null}
      onClose={() => { if (!busy) onClose(); }}
      title="Tandai sudah direfund?"
      description={order ? `Pastikan dana ${formatRupiah(order.total)} untuk order ${order.code} sudah dikembalikan lewat dashboard Xendit. Status order tidak bisa dikembalikan ke Perlu Refund setelah disimpan.` : ""}
      closeLabel="Tutup tandai refund"
      busy={busy}
    >
      <form className="form" onSubmit={submit}>
        <label>
          Nomor referensi refund
          <input required minLength={3} maxLength={100} autoComplete="off" spellCheck={false} className="mono"
            value={reference} onChange={(e) => setReference(e.target.value)} disabled={busy} />
          <span className="field-help">Salin dari detail refund di dashboard Xendit, misalnya rfd-…</span>
        </label>
        {error && <p className="alert" role="alert">{error}</p>}
        <div className="checkout-modal__actions">
          <button type="button" className="btn btn--outline" onClick={onClose} disabled={busy}>Batal</button>
          <button className="btn btn--primary" disabled={busy}>{busy ? "Menyimpan…" : "Tandai sudah direfund"}</button>
        </div>
      </form>
    </Modal>
  );
}
