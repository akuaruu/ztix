import { useCallback, useEffect, useRef, useState } from "react";
import { isMissingEndpoint } from "../lib/errors";

interface PollingOptions {
  /** Jeda antarpermintaan dalam milidetik. 0 atau null menghentikan polling. */
  interval: number | null;
  enabled?: boolean;
  /**
   * Pertahankan data lama saat fetcher berganti, misalnya saat pindah halaman,
   * agar daftar tidak berkedip menjadi skeleton. `loading` tetap true sampai
   * data baru tiba sehingga UI bisa menandai daftar sebagai sedang dimuat.
   */
  keepPrevious?: boolean;
}

export interface PollingState<T> {
  data: T | null;
  error: unknown;
  loading: boolean;
  /** true bila endpoint belum ada di backend. Polling berhenti sampai refresh manual. */
  missing: boolean;
  lastUpdated: Date | null;
  refresh: () => Promise<void>;
}

/**
 * Pembaruan "real-time" lewat polling. Dipilih karena halaman checkout sudah
 * memakai pola yang sama dan tidak butuh koneksi tambahan di server.
 * - Berhenti saat tab tidak terlihat, lalu langsung memuat ulang saat terlihat lagi.
 * - Respons lama dibuang bila sudah ada permintaan yang lebih baru.
 * - `fetcher` wajib stabil (bungkus dengan useCallback). Saat fetcher berganti,
 *   misalnya karena filter berubah, data dimuat ulang.
 */
export function usePolling<T>(
  fetcher: () => Promise<T>,
  { interval, enabled = true, keepPrevious = false }: PollingOptions,
): PollingState<T> {
  const [data, setData] = useState<T | null>(null);
  const [error, setError] = useState<unknown>(null);
  const [loading, setLoading] = useState(true);
  const [missing, setMissing] = useState(false);
  const [lastUpdated, setLastUpdated] = useState<Date | null>(null);
  const seq = useRef(0);
  const fetcherRef = useRef(fetcher);
  fetcherRef.current = fetcher;

  const run = useCallback(async () => {
    const id = ++seq.current;
    try {
      const next = await fetcherRef.current();
      if (id !== seq.current) return;
      setData(next);
      setError(null);
      setMissing(false);
      setLastUpdated(new Date());
    } catch (err) {
      if (id !== seq.current) return;
      setError(err);
      setMissing(isMissingEndpoint(err));
    } finally {
      if (id === seq.current) setLoading(false);
    }
  }, []);

  useEffect(() => {
    if (!enabled) return;
    // Sumber data berganti (misalnya filter event): buang data lama agar tidak tampil sesaat,
    // kecuali pemanggil memilih mempertahankannya.
    if (!keepPrevious) setData(null);
    setLoading(true);
    run();
  }, [enabled, run, fetcher, keepPrevious]);

  useEffect(() => {
    if (!enabled || !interval || missing) return;
    let timer: ReturnType<typeof setInterval> | undefined;
    const start = () => {
      stop();
      timer = setInterval(() => {
        if (!document.hidden) run();
      }, interval);
    };
    const stop = () => {
      if (timer) clearInterval(timer);
      timer = undefined;
    };
    const onVisible = () => {
      if (document.hidden) return stop();
      run();
      start();
    };
    start();
    document.addEventListener("visibilitychange", onVisible);
    return () => {
      stop();
      document.removeEventListener("visibilitychange", onVisible);
    };
  }, [enabled, interval, missing, run]);

  return { data, error, loading, missing, lastUpdated, refresh: run };
}
