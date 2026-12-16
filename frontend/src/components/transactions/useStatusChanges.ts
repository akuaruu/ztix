import { useEffect, useRef, useState } from "react";
import type { OrderSummary } from "../../api/types";
import { orderStatusLabel } from "../../lib/format";

/**
 * Mendeteksi order yang statusnya berubah di antara dua kali polling. Hasilnya
 * dipakai untuk menyorot baris sebentar dan mengumumkan perubahan ke pembaca
 * layar lewat aria-live, sehingga perubahan "real-time" tidak terlewat.
 */
export function useStatusChanges(orders: OrderSummary[] | undefined) {
  const prev = useRef<Map<string, string> | null>(null);
  const [changed, setChanged] = useState<Set<string>>(new Set());
  const [announcement, setAnnouncement] = useState("");

  useEffect(() => {
    if (!orders) return;
    const next = new Map(orders.map((o) => [o.id, o.status]));
    const before = prev.current;
    prev.current = next;
    if (!before) return; // muatan pertama bukan perubahan

    const moved = orders.filter((o) => before.has(o.id) && before.get(o.id) !== o.status);
    const [first] = moved;
    if (!first) return;

    setChanged(new Set(moved.map((o) => o.id)));
    setAnnouncement(
      moved.length === 1
        ? `Pesanan ${first.code} sekarang ${orderStatusLabel[first.status]}.`
        : `${moved.length} pesanan berubah status.`,
    );
  }, [orders]);

  useEffect(() => {
    if (changed.size === 0) return;
    const t = setTimeout(() => setChanged(new Set()), 2500);
    return () => clearTimeout(t);
  }, [changed]);

  return { changed, announcement };
}
