import type { OrderListResponse, OrderStatus } from "../../api/types";

export type StatusFilterKey = "all" | "pending" | "paid" | "expired" | "failed" | "refund";

/** Kelompok filter mengikuti label status order di laporan (PRD 10.6). */
export const STATUS_FILTERS: { key: StatusFilterKey; label: string; statuses: OrderStatus[] | null }[] = [
  { key: "all", label: "Semua", statuses: null },
  { key: "pending", label: "Menunggu Pembayaran", statuses: ["AWAITING_PAYMENT"] },
  { key: "paid", label: "Lunas", statuses: ["PAID"] },
  { key: "expired", label: "Kedaluwarsa", statuses: ["EXPIRED"] },
  { key: "failed", label: "Gagal & Dibatalkan", statuses: ["FAILED", "CANCELLED"] },
  { key: "refund", label: "Refund", statuses: ["NEEDS_REFUND", "REFUNDED"] },
];

export const parseStatusFilter = (v: string | null): StatusFilterKey =>
  STATUS_FILTERS.some((f) => f.key === v) ? (v as StatusFilterKey) : "all";

/** Status yang dikirim ke server sebagai ?status=. Kosong berarti semua status. */
export function statusesFor(key: StatusFilterKey): OrderStatus[] {
  return STATUS_FILTERS.find((f) => f.key === key)?.statuses ?? [];
}

/**
 * Angka pada tombol filter diambil dari `counts` server, yang menghitung semua
 * order tanpa filter status. Penyaringan dan urutan (menunggu pembayaran dulu,
 * lalu terbaru) juga dikerjakan server agar konsisten antarhalaman.
 */
export function countByFilter(counts: OrderListResponse["counts"] | undefined) {
  const result = {} as Record<StatusFilterKey, number>;
  const all = Object.values(counts ?? {}).reduce((s, n) => s + (n ?? 0), 0);
  for (const f of STATUS_FILTERS) {
    result[f.key] = f.statuses ? f.statuses.reduce((s, st) => s + (counts?.[st] ?? 0), 0) : all;
  }
  return result;
}
