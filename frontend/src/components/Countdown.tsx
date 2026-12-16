import { useEffect, useRef, useState } from "react";

interface Props {
  expiresAt: string;
  serverTime: string; // dari backend, agar tidak bergantung jam perangkat pembeli
  onExpire?: () => void;
}

/** Hitung mundur hold (FR-08). Pembacaan layar hanya diumumkan tiap menit agar tidak berisik. */
export function Countdown({ expiresAt, serverTime, onExpire }: Props) {
  const offset = useRef(new Date(serverTime).getTime() - Date.now());
  const target = new Date(expiresAt).getTime();
  const calc = () => Math.max(0, target - (Date.now() + offset.current));
  const [left, setLeft] = useState(calc);
  const fired = useRef(false);

  useEffect(() => {
    const t = setInterval(() => {
      const l = calc();
      setLeft(l);
      if (l === 0 && !fired.current) {
        fired.current = true;
        onExpire?.();
      }
    }, 1000);
    return () => clearInterval(t);
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [expiresAt]);

  const total = Math.ceil(left / 1000);
  const mm = String(Math.floor(total / 60)).padStart(2, "0");
  const ss = String(total % 60).padStart(2, "0");
  const urgent = total <= 120;

  return (
    <div className={`countdown${urgent ? " countdown--urgent" : ""}`}>
      <span className="countdown__label">Kursimu ditahan selama</span>
      <span className="countdown__time" role="timer" aria-live="off">{mm}:{ss}</span>
      <span className="visually-hidden" aria-live="polite">{`${Math.ceil(total / 60)} menit tersisa`}</span>
      {urgent && total > 0 && <span className="countdown__warn">Segera selesaikan pembayaran.</span>}
    </div>
  );
}
