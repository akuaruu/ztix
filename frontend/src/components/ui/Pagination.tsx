import { useCallback, useEffect } from "react";
import { useSearchParams } from "react-router-dom";
import { ChevronLeftIcon, ChevronRightIcon } from "../Icons";

export const PAGE_SIZES = [10, 20, 50] as const;
const DEFAULT_SIZE = 20;

/**
 * Halaman dan ukuran halaman disimpan di query string (?page=3&size=50) agar
 * tautan bisa dibagikan dan tombol kembali browser mengembalikan posisi.
 * Nilai yang tidak sah jatuh ke halaman 1 dan ukuran bawaan.
 */
export function usePageParams() {
  const [params, setParams] = useSearchParams();
  const rawPage = Number(params.get("page"));
  const rawSize = Number(params.get("size"));
  const page = Number.isInteger(rawPage) && rawPage > 1 ? rawPage : 1;
  const pageSize = (PAGE_SIZES as readonly number[]).includes(rawSize) ? rawSize : DEFAULT_SIZE;

  const update = useCallback(
    (changes: Record<string, string | null>, replace = false) => {
      setParams(
        (prev) => {
          const next = new URLSearchParams(prev);
          for (const [k, v] of Object.entries(changes)) {
            if (v === null) next.delete(k);
            else next.set(k, v);
          }
          return next;
        },
        { replace },
      );
    },
    [setParams],
  );

  const setPage = useCallback((n: number, replace = false) => update({ page: n > 1 ? String(n) : null }, replace), [update]);
  const setPageSize = useCallback(
    (n: number) => update({ size: n === DEFAULT_SIZE ? null : String(n), page: null }),
    [update],
  );
  return { page, pageSize, setPage, setPageSize };
}

/**
 * Bila data berkurang (misalnya order berpindah status) dan halaman sekarang
 * melewati halaman terakhir, pindah ke halaman terakhir tanpa menambah riwayat.
 */
export function useClampPage(page: number, totalPages: number | undefined, setPage: (n: number, replace?: boolean) => void) {
  useEffect(() => {
    if (totalPages !== undefined && totalPages > 0 && page > totalPages) setPage(totalPages, true);
  }, [page, totalPages, setPage]);
}

/** Nomor halaman yang ditampilkan: pertama, terakhir, dan sekitar halaman aktif. */
export function pageItems(page: number, totalPages: number): (number | "gap")[] {
  if (totalPages <= 7) return Array.from({ length: totalPages }, (_, i) => i + 1);
  const keep = new Set([1, totalPages, page - 1, page, page + 1]);
  if (page <= 4) [2, 3, 4, 5].forEach((n) => keep.add(n));
  if (page >= totalPages - 3) [totalPages - 4, totalPages - 3, totalPages - 2, totalPages - 1].forEach((n) => keep.add(n));
  const sorted = [...keep].filter((n) => n >= 1 && n <= totalPages).sort((a, b) => a - b);
  const out: (number | "gap")[] = [];
  sorted.forEach((n, i) => {
    const prev = sorted[i - 1];
    if (prev !== undefined && n - prev > 1) out.push("gap");
    out.push(n);
  });
  return out;
}

interface PaginationProps {
  page: number;
  pageSize: number;
  total: number;
  totalPages: number;
  /** Kata benda untuk ringkasan, misalnya "transaksi". */
  noun: string;
  onPage: (n: number) => void;
  onPageSize: (n: number) => void;
  busy?: boolean;
}

export function Pagination({ page, pageSize, total, totalPages, noun, onPage, onPageSize, busy }: PaginationProps) {
  if (total === 0) return null;
  const from = (page - 1) * pageSize + 1;
  const to = Math.min(page * pageSize, total);

  return (
    <nav className="pagination" aria-label={`Halaman ${noun}`}>
      <p className="pagination__summary" aria-live="polite">
        {from > total ? `Tidak ada ${noun} di halaman ini` : `${from}–${to} dari ${total} ${noun}`}
      </p>

      {totalPages > 1 && (
        <div className="pagination__pages">
          <button
            type="button"
            className="pagination__step"
            onClick={() => onPage(page - 1)}
            disabled={page <= 1 || busy}
            aria-label="Halaman sebelumnya"
          >
            <ChevronLeftIcon />
          </button>
          <ol className="pagination__list">
            {pageItems(page, totalPages).map((n, i) =>
              n === "gap" ? (
                <li key={`gap-${i}`} className="pagination__gap" aria-hidden="true">…</li>
              ) : (
                <li key={n}>
                  <button
                    type="button"
                    className="pagination__num"
                    aria-current={n === page ? "page" : undefined}
                    aria-label={`Halaman ${n}`}
                    onClick={() => n !== page && onPage(n)}
                    disabled={busy && n !== page}
                  >
                    {n}
                  </button>
                </li>
              ),
            )}
          </ol>
          <span className="pagination__compact">Halaman {page} dari {totalPages}</span>
          <button
            type="button"
            className="pagination__step"
            onClick={() => onPage(page + 1)}
            disabled={page >= totalPages || busy}
            aria-label="Halaman berikutnya"
          >
            <ChevronRightIcon />
          </button>
        </div>
      )}

      <label className="pagination__size">
        <span>Per halaman</span>
        <select value={pageSize} onChange={(e) => onPageSize(Number(e.target.value))}>
          {PAGE_SIZES.map((n) => (
            <option key={n} value={n}>{n}</option>
          ))}
        </select>
      </label>
    </nav>
  );
}
