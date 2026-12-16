import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import { Link, useSearchParams } from "react-router-dom";
import { api } from "../../api/client";
import { StatusFilterBar } from "../../components/transactions/StatusFilterBar";
import { countByFilter, parseStatusFilter, statusesFor, STATUS_FILTERS } from "../../components/transactions/statusFilter";
import { TransactionDetailModal } from "../../components/transactions/TransactionDetailModal";
import { TransactionItem } from "../../components/transactions/TransactionItem";
import { useStatusChanges } from "../../components/transactions/useStatusChanges";
import { LiveStatus } from "../../components/ui/LiveStatus";
import { Pagination, useClampPage, usePageParams } from "../../components/ui/Pagination";
import { EmptyState, SkeletonRows, UnavailableState } from "../../components/ui/States";
import { usePolling } from "../../hooks/usePolling";
import { useServerClock } from "../../hooks/useServerClock";
import { errorText } from "../../lib/errors";

/** Selama ada order menunggu pembayaran, status dicek tiap 5 detik seperti halaman checkout. */
const FAST = 5_000;
const SLOW = 30_000;

/** Riwayat transaksi pembeli dengan status real-time (FR-10, FR-11, FR-12). */
export function MyTransactionsPage() {
  const [params] = useSearchParams();
  const filter = parseStatusFilter(params.get("status"));
  const { page, pageSize, setPage, setPageSize } = usePageParams();
  const [detailId, setDetailId] = useState<string | null>(null);
  const top = useRef<HTMLElement>(null);

  // Penyaringan, urutan, dan pembagian halaman dikerjakan server.
  const fetcher = useCallback(
    () => api.myOrders({ page, pageSize, status: statusesFor(filter) }),
    [page, pageSize, filter],
  );
  const [interval, setIntervalMs] = useState(FAST);
  const poll = usePolling(fetcher, { interval, keepPrevious: true });

  const data = poll.data;
  const orders = data?.orders;
  const hasPending = (data?.counts.AWAITING_PAYMENT ?? 0) > 0;
  // Perlambat polling bila tidak ada lagi yang ditunggu.
  useEffect(() => {
    if (data) setIntervalMs(hasPending ? FAST : SLOW);
  }, [data, hasPending]);
  useClampPage(page, data?.totalPages, setPage);

  const now = useServerClock(data?.serverTime, hasPending);
  const { changed, announcement } = useStatusChanges(orders);
  const counts = useMemo(() => countByFilter(data?.counts), [data?.counts]);
  const detail = orders?.find((o) => o.id === detailId) ?? null;
  const filterLabel = STATUS_FILTERS.find((f) => f.key === filter)?.label ?? "";

  const goTo = (n: number) => {
    setPage(n);
    top.current?.scrollIntoView({ block: "start" });
  };

  if (poll.missing) return <UnavailableState what="Riwayat transaksi" />;
  if (poll.loading && !data) return <SkeletonRows label="Memuat transaksi" />;
  if (!data) {
    return (
      <div className="alert" role="alert">
        {errorText(poll.error, "Riwayat transaksi tidak dapat dimuat.")}{" "}
        <button type="button" className="btn btn--link" onClick={poll.refresh}>Coba lagi</button>
      </div>
    );
  }

  return (
    <section ref={top} className="buyer-hub__panel" aria-label="Riwayat transaksi">
      <div className="tx-toolbar">
        <StatusFilterBar active={filter} counts={counts} />
        <LiveStatus lastUpdated={poll.lastUpdated} everySeconds={interval / 1000} failing={Boolean(poll.error)} onRefresh={poll.refresh} />
      </div>
      <p className="visually-hidden" aria-live="polite">{announcement}</p>

      {counts.all === 0 ? (
        <EmptyState title="Belum ada transaksi" action={<Link to="/events" className="btn btn--primary">Jelajah event</Link>}>
          Setiap pesanan yang kamu buat, termasuk yang belum dibayar, akan tercatat di sini.
        </EmptyState>
      ) : data.total === 0 ? (
        <EmptyState title={`Tidak ada transaksi ${filterLabel.toLowerCase()}`}>
          Pilih filter lain untuk melihat transaksi lainnya.
        </EmptyState>
      ) : (
        <ul className="tx-items" aria-busy={poll.loading || undefined}>
          {data.orders.map((o) => (
            <TransactionItem key={o.id} order={o} now={now} highlighted={changed.has(o.id)} onDetail={() => setDetailId(o.id)} />
          ))}
        </ul>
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

      <TransactionDetailModal order={detail} audience="buyer" now={now} onClose={() => setDetailId(null)} />
    </section>
  );
}
