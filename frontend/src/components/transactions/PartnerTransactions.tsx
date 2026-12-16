import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import { useSearchParams } from "react-router-dom";
import { api } from "../../api/client";
import { usePolling } from "../../hooks/usePolling";
import { formatRemaining, useServerClock } from "../../hooks/useServerClock";
import { errorText } from "../../lib/errors";
import { formatDateTime, formatRupiah } from "../../lib/format";
import { LiveStatus } from "../ui/LiveStatus";
import { Pagination, useClampPage, usePageParams } from "../ui/Pagination";
import { EmptyState, SkeletonRows, UnavailableState } from "../ui/States";
import { OrderStatusBadge } from "../ui/StatusBadge";
import { StatusFilterBar } from "./StatusFilterBar";
import { countByFilter, parseStatusFilter, statusesFor } from "./statusFilter";
import { TransactionDetailModal } from "./TransactionDetailModal";
import { useStatusChanges } from "./useStatusChanges";

const INTERVAL = 10_000;
const SEARCH_DELAY = 350;
/** Sama dengan monitor.MaxQueryLength di backend. */
const MAX_QUERY = 100;

/**
 * Transaksi untuk Event Partner, diperbarui tiap 10 detik. Dipakai di tab
 * Transaksi satu event (eventId diisi) dan di halaman Transaksi semua event.
 */
export function PartnerTransactions({ eventId }: { eventId?: string }) {
  const [params, setParams] = useSearchParams();
  const filter = parseStatusFilter(params.get("status"));
  const q = params.get("q") ?? "";
  const { page, pageSize, setPage, setPageSize } = usePageParams();
  const [query, setQuery] = useState(q);
  const [detailId, setDetailId] = useState<string | null>(null);
  const top = useRef<HTMLElement>(null);

  // Pencarian dikirim ke server setelah pengguna berhenti mengetik, lalu kembali ke halaman 1.
  useEffect(() => {
    const next = query.trim().slice(0, MAX_QUERY);
    if (next === q) return;
    const t = setTimeout(() => {
      setParams(
        (prev) => {
          const p = new URLSearchParams(prev);
          if (next) p.set("q", next);
          else p.delete("q");
          p.delete("page");
          return p;
        },
        { replace: true },
      );
    }, SEARCH_DELAY);
    return () => clearTimeout(t);
  }, [query, q, setParams]);

  const fetcher = useCallback(
    () => api.organizer.orders({ eventId, page, pageSize, status: statusesFor(filter), q }),
    [eventId, page, pageSize, filter, q],
  );
  const poll = usePolling(fetcher, { interval: INTERVAL, keepPrevious: true });
  const data = poll.data;
  const orders = data?.orders;
  const hasPending = (data?.counts.AWAITING_PAYMENT ?? 0) > 0;
  const now = useServerClock(data?.serverTime, hasPending);
  const { changed, announcement } = useStatusChanges(orders);
  useClampPage(page, data?.totalPages, setPage);

  const counts = useMemo(() => countByFilter(data?.counts), [data?.counts]);
  const detail = orders?.find((o) => o.id === detailId) ?? null;

  const goTo = (n: number) => {
    setPage(n);
    top.current?.scrollIntoView({ block: "start" });
  };

  if (poll.missing) return <UnavailableState what="Data transaksi" />;
  if (poll.loading && !data) return <SkeletonRows label="Memuat transaksi" />;
  if (!data) {
    return (
      <div className="alert" role="alert">
        {errorText(poll.error, "Data transaksi tidak dapat dimuat.")}{" "}
        <button type="button" className="btn btn--link" onClick={poll.refresh}>Coba lagi</button>
      </div>
    );
  }

  return (
    <section ref={top} className="partner-stack" aria-label="Transaksi">
      <dl className="stat-line">
        <div><dt>Pendapatan tiket lunas</dt><dd>{formatRupiah(data.summary.revenue)}</dd></div>
        <div><dt>Tiket terjual</dt><dd>{data.summary.ticketsSold}</dd></div>
        <div><dt>Menunggu pembayaran</dt><dd>{counts.pending}</dd></div>
        {counts.refund > 0 && <div className="stat-line__warn"><dt>Perlu refund</dt><dd>{counts.refund}</dd></div>}
      </dl>

      <div className="tx-toolbar">
        <StatusFilterBar active={filter} counts={counts} />
        <LiveStatus lastUpdated={poll.lastUpdated} everySeconds={INTERVAL / 1000} failing={Boolean(poll.error)} onRefresh={poll.refresh} />
      </div>
      <label className="search-field">
        <span className="visually-hidden">Cari kode order, nama, atau email pembeli</span>
        <input
          type="search"
          placeholder="Cari kode order, nama, atau email pembeli"
          value={query}
          maxLength={MAX_QUERY}
          onChange={(e) => setQuery(e.target.value)}
        />
      </label>
      <p className="visually-hidden" aria-live="polite">{announcement}</p>

      {counts.all === 0 && !q ? (
        <EmptyState title="Belum ada transaksi">
          Pesanan pembeli muncul di sini begitu kursi atau kuota ditahan, lengkap dengan statusnya sampai lunas atau kedaluwarsa.
        </EmptyState>
      ) : data.total === 0 ? (
        <EmptyState title="Tidak ada transaksi yang cocok">Ubah filter status atau kata pencarian.</EmptyState>
      ) : (
        <div className="table-wrap" aria-busy={poll.loading || undefined}>
          <table className="table tx-table">
            <thead>
              <tr>
                <th>Order</th>
                <th>Pembeli</th>
                {!eventId && <th>Event</th>}
                <th>Zona</th>
                <th className="num">Total</th>
                <th>Status</th>
                <th><span className="visually-hidden">Aksi</span></th>
              </tr>
            </thead>
            <tbody>
              {data.orders.map((o) => {
                const remaining = new Date(o.holdExpiresAt).getTime() - now;
                return (
                  <tr key={o.id} className={changed.has(o.id) ? "is-changed" : undefined}>
                    <td>
                      <span className="mono table__primary">{o.code}</span>
                      <span className="muted table__sub">{formatDateTime(o.createdAt)}</span>
                    </td>
                    <td>
                      <span className="table__primary">{o.buyerName}</span>
                      <span className="muted table__sub">{o.buyerEmail}</span>
                    </td>
                    {!eventId && <td>{o.eventTitle}</td>}
                    <td>
                      {o.zoneName}
                      <span className="muted table__sub">{o.seatLabels.length > 0 ? o.seatLabels.join(", ") : `${o.quantity} tiket`}</span>
                    </td>
                    <td className="num">{formatRupiah(o.total)}</td>
                    <td>
                      <OrderStatusBadge status={o.status} />
                      {o.status === "AWAITING_PAYMENT" && (
                        <span className="muted table__sub mono">{remaining > 0 ? `sisa ${formatRemaining(remaining)}` : "waktu habis"}</span>
                      )}
                    </td>
                    <td>
                      <button type="button" className="btn btn--outline btn--sm" onClick={() => setDetailId(o.id)}>
                        Rincian<span className="visually-hidden"> {o.code}</span>
                      </button>
                    </td>
                  </tr>
                );
              })}
            </tbody>
          </table>
        </div>
      )}

      <Pagination
        page={data.page}
        pageSize={data.pageSize}
        total={data.total}
        totalPages={data.totalPages}
        noun="transaksi"
        onPage={goTo}
        onPageSize={setPageSize}
        busy={poll.loading}
      />

      <TransactionDetailModal order={detail} audience="partner" now={now} onClose={() => setDetailId(null)} />
    </section>
  );
}
