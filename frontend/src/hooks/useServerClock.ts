import { useEffect, useState } from "react";

/**
 * Waktu "sekarang" menurut server (FR-08). Selisih jam perangkat dihitung dari
 * serverTime terakhir, lalu jam berdetak tiap detik hanya selama `ticking` true
 * agar daftar tanpa order menunggu tidak me-render ulang terus.
 */
export function useServerClock(serverTime: string | undefined, ticking: boolean) {
  const [offset, setOffset] = useState(0);
  const [now, setNow] = useState(() => Date.now());

  useEffect(() => {
    if (!serverTime) return;
    const t = new Date(serverTime).getTime();
    if (!Number.isNaN(t)) setOffset(t - Date.now());
  }, [serverTime]);

  useEffect(() => {
    setNow(Date.now());
    if (!ticking) return;
    const timer = setInterval(() => setNow(Date.now()), 1000);
    return () => clearInterval(timer);
  }, [ticking]);

  return now + offset;
}

/** "04:59" dari sisa milidetik. */
export function formatRemaining(ms: number) {
  const total = Math.max(0, Math.ceil(ms / 1000));
  const mm = String(Math.floor(total / 60)).padStart(2, "0");
  const ss = String(total % 60).padStart(2, "0");
  return `${mm}:${ss}`;
}
