import { useCallback, useEffect, useRef, useState, type FormEvent } from "react";
import { useNavigate, useSearchParams } from "react-router-dom";
import { api, ApiError } from "../../api/client";
import type { CheckInResult, StaffEvent } from "../../api/types";
import { cameraSupport, QrScanner } from "../../components/checkin/QrScanner";
import { CameraIcon, CheckIcon, KeyboardIcon, XCircleIcon } from "../../components/Icons";
import { errorText, isMissingEndpoint } from "../../lib/errors";
import { formatDateTime } from "../../lib/format";
import { useSession } from "../../lib/session";

const reasonText: Record<NonNullable<CheckInResult["reason"]>, string> = {
  NOT_FOUND: "Tiket tidak ditemukan. Minta pembeli membuka e-ticket dari akun ZTix-nya.",
  ALREADY_USED: "QR ini sudah dipakai untuk masuk.",
  WRONG_EVENT: "Tiket ini untuk event lain.",
};

interface ScanEntry {
  key: number;
  at: Date;
  result: CheckInResult;
}

const clock = new Intl.DateTimeFormat("id-ID", { hour: "2-digit", minute: "2-digit", second: "2-digit" });
/** QR yang sama dari kamera diabaikan sampai tidak terlihat selama jeda ini, agar satu tiket tidak terkirim berkali-kali. */
const SAME_CODE_COOLDOWN = 4_000;
/** Pemindaian kamera dijeda sebentar agar petugas sempat membaca hasil. */
const RESULT_PAUSE = 1_800;

/** Pemindai tiket untuk petugas (UC-13, FR-14, NFR-07). */
export function ScannerPage() {
  const [params, setParams] = useSearchParams();
  const eventId = params.get("event") ?? "";
  const [events, setEvents] = useState<StaffEvent[] | null>(null);
  const [eventsMissing, setEventsMissing] = useState(false);
  const [manualEventId, setManualEventId] = useState("");

  // Kamera dicoba lebih dulu di semua ponsel. Bila tidak bisa dibuka, tab Kamera
  // menjelaskan alasannya dan petugas tetap bisa memakai Ketik kode.
  const [mode, setMode] = useState<"camera" | "manual">(cameraSupport() === "ok" ? "camera" : "manual");
  const [token, setToken] = useState("");
  const [busy, setBusy] = useState(false);
  const [paused, setPaused] = useState(false);
  const [result, setResult] = useState<CheckInResult | null>(null);
  const [error, setError] = useState("");
  const [history, setHistory] = useState<ScanEntry[]>([]);
  /** Lama validasi di server dalam milidetik, ditampilkan agar NFR-07 (≤ 1 detik) terlihat. */
  const [elapsed, setElapsed] = useState<number | null>(null);
  const last = useRef<{ code: string; at: number } | null>(null);
  const tokenInput = useRef<HTMLInputElement>(null);
  const navigate = useNavigate();
  const { logout } = useSession();

  const chooseEvent = useCallback(
    (id: string) => {
      setParams(id ? { event: id } : {}, { replace: true });
      setResult(null);
      setHistory([]);
    },
    [setParams],
  );

  useEffect(() => {
    api
      .staffEvents()
      .then((list) => {
        setEvents(list);
        const [only] = list;
        if (!eventId && only && list.length === 1) chooseEvent(only.id);
      })
      .catch((e) => {
        setEvents([]);
        if (isMissingEndpoint(e)) setEventsMissing(true);
        else setError(errorText(e, "Daftar event tidak dapat dimuat."));
      });
    // Hanya sekali saat halaman dibuka.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, []);

  const validate = useCallback(
    async (raw: string) => {
      const code = raw.trim();
      if (!code || !eventId || busy) return;
      const now = Date.now();
      // Jendela geser: selama QR yang sama masih terlihat kamera, jangan kirim ulang.
      // Kode baru terkirim lagi hanya setelah QR itu hilang dari bingkai selama jeda ini.
      if (last.current && last.current.code === code && now - last.current.at < SAME_CODE_COOLDOWN) {
        last.current.at = now;
        return;
      }
      last.current = { code, at: now };

      setBusy(true);
      setPaused(true);
      setError("");
      setElapsed(null);
      const t0 = performance.now();
      try {
        const res = await api.checkIn(eventId, code);
        setElapsed(Math.round(performance.now() - t0));
        setResult(res);
        setHistory((h) => [{ key: now, at: new Date(), result: res }, ...h].slice(0, 8));
        navigator.vibrate?.(res.valid ? 80 : [120, 80, 120]);
      } catch (err) {
        setElapsed(null);
        setResult(null);
        last.current = null; // izinkan pindai ulang kode yang sama setelah gagal jaringan
        if (err instanceof ApiError && err.status === 401) {
          // Session dihapus server, misalnya karena akses petugas dicabut dari semua event.
          await logout();
          navigate("/checkin/login", { replace: true, state: { notice: "Sesi berakhir. Silakan masuk lagi." } });
          return;
        }
        if (err instanceof ApiError && err.status === 403)
          setError("Akun ini tidak lagi ditugaskan untuk event ini. Hubungi Event Partner atau pilih event lain.");
        else setError(errorText(err, "Gagal memvalidasi. Periksa koneksi lalu pindai ulang."));
      } finally {
        setBusy(false);
        setTimeout(() => setPaused(false), RESULT_PAUSE);
      }
    },
    [eventId, busy, logout, navigate],
  );

  const submitManual = async (e: FormEvent) => {
    e.preventDefault();
    last.current = null; // input manual selalu dikirim
    await validate(token);
    setToken("");
    tokenInput.current?.focus();
  };

  const currentEvent = events?.find((ev) => ev.id === eventId);
  const validCount = history.filter((h) => h.result.valid).length;

  // ---------- Pilih event ----------
  if (!eventId) {
    return (
      <main className="staff-main">
        <h1>Pilih event</h1>
        {error && <p className="alert" role="alert">{error}</p>}
        {!events ? (
          <p className="muted" role="status">Memuat event yang ditugaskan…</p>
        ) : eventsMissing ? (
          <form className="panel form" onSubmit={(e) => { e.preventDefault(); chooseEvent(manualEventId.trim()); }}>
            <p className="muted">Masukkan ID event yang diberikan Event Partner.</p>
            <label>ID event<input required value={manualEventId} onChange={(e) => setManualEventId(e.target.value)} spellCheck={false} /></label>
            <button className="btn btn--primary btn--block">Mulai memindai</button>
          </form>
        ) : events.length === 0 ? (
          <div className="empty"><p className="empty__title">Belum ada event yang ditugaskan</p><p>Minta Event Partner menambahkan akunmu sebagai petugas event.</p></div>
        ) : (
          <ul className="staff-events">
            {events.map((ev) => (
              <li key={ev.id}>
                <button type="button" className="staff-event" onClick={() => chooseEvent(ev.id)}>
                  <strong>{ev.title}</strong>
                  <span className="muted">{ev.venueName} · {formatDateTime(ev.startAt)}</span>
                </button>
              </li>
            ))}
          </ul>
        )}
      </main>
    );
  }

  // ---------- Pindai ----------
  return (
    <main className="staff-main">
      <div className="staff-event-head">
        <div>
          <p className="muted">Memindai untuk</p>
          <h1>{currentEvent?.title ?? <span className="mono">{eventId}</span>}</h1>
        </div>
        {(events?.length ?? 0) !== 1 && (
          <button type="button" className="btn btn--outline btn--sm" onClick={() => chooseEvent("")}>Ganti event</button>
        )}
      </div>

      <div className="segmented" role="radiogroup" aria-label="Cara memindai">
        <button type="button" role="radio" aria-checked={mode === "camera"} className={mode === "camera" ? "is-active" : undefined} onClick={() => setMode("camera")}>
          <CameraIcon width={16} height={16} /> Kamera
        </button>
        <button type="button" role="radio" aria-checked={mode === "manual"} className={mode === "manual" ? "is-active" : undefined} onClick={() => setMode("manual")}>
          <KeyboardIcon width={16} height={16} /> Ketik kode
        </button>
      </div>

      {mode === "camera" ? (
        <QrScanner active={!paused && !busy} onDetect={validate}>
          {/* Hasil tampil sebagai lapisan di atas kamera. Kamera tetap menyala dan
              pemindaian berikutnya otomatis aktif lagi setelah jeda singkat. */}
          <div className="scan-overlay-slot" aria-live="assertive">
            {busy ? (
              <div className="scan-overlay" role="status">
                <div className="scan-overlay__card scan-overlay__card--busy">
                  <span className="scan-spinner" aria-hidden="true" />
                  <p className="scan-overlay__title">Memproses…</p>
                </div>
              </div>
            ) : paused && (result || error) ? (
              <div className="scan-overlay" onClick={() => setPaused(false)}>
                <div className={`scan-overlay__card ${result?.valid ? "scan-overlay__card--ok" : "scan-overlay__card--fail"}`}>
                  {result?.valid ? <CheckIcon width={40} height={40} /> : <XCircleIcon width={40} height={40} />}
                  <p className="scan-overlay__title">
                    {!result ? "Gagal" : result.valid ? "Valid" : result.reason === "ALREADY_USED" ? "Sudah dipakai" : "Ditolak"}
                  </p>
                  {result?.valid ? (
                    <p className="scan-result__seat">{result.zoneName}{result.seatLabel && ` · Kursi ${result.seatLabel}`}</p>
                  ) : (
                    <p>{result ? reasonText[result.reason ?? "NOT_FOUND"] : error}</p>
                  )}
                  {result?.reason === "ALREADY_USED" && result.checkedInAt && <p>Masuk sebelumnya: {formatDateTime(result.checkedInAt)}</p>}
                  {elapsed !== null && <p className="scan-overlay__time">Diproses dalam {elapsed} ms</p>}
                </div>
              </div>
            ) : null}
          </div>
        </QrScanner>
      ) : (
        <form className="panel form" onSubmit={submitManual}>
          <label>
            Kode tiket
            <input ref={tokenInput} required autoFocus autoComplete="off" spellCheck={false} value={token} onChange={(e) => setToken(e.target.value)} />
            <span className="field-help">Bisa juga dipakai dengan pemindai QR eksternal yang bekerja seperti keyboard.</span>
          </label>
          <button className="btn btn--primary btn--block" disabled={busy}>{busy ? "Memvalidasi…" : "Validasi"}</button>
        </form>
      )}

      {error && <p className="alert" role="alert">{error}</p>}

      <div aria-live="assertive" role="status" className="scan-result-slot">
        {mode === "manual" && result && (
          <div className={`result scan-result ${result.valid ? "result--ok" : "result--fail"}`}>
            <h2>
              {result.valid ? <CheckIcon width={32} height={32} /> : <XCircleIcon width={32} height={32} />}
              {result.valid ? "Valid" : result.reason === "ALREADY_USED" ? "Sudah dipakai" : "Ditolak"}
            </h2>
            {result.valid ? (
              <p className="scan-result__seat">{result.zoneName}{result.seatLabel && ` · Kursi ${result.seatLabel}`}</p>
            ) : (
              <p>{reasonText[result.reason ?? "NOT_FOUND"]}</p>
            )}
            {result.reason === "ALREADY_USED" && result.checkedInAt && <p>Masuk sebelumnya: {formatDateTime(result.checkedInAt)}</p>}
            {elapsed !== null && <p className="muted">Diproses dalam {elapsed} ms</p>}
          </div>
        )}
      </div>

      {history.length > 0 && (
        <section aria-labelledby="hist-h" className="scan-history">
          <h2 id="hist-h">Pindaian terakhir <span className="muted">· {validCount} valid, {history.length - validCount} ditolak</span></h2>
          <ol>
            {history.map((h) => (
              <li key={h.key} className={h.result.valid ? "is-ok" : "is-fail"}>
                <span className="mono">{clock.format(h.at)}</span>
                <span>{h.result.valid ? "Valid" : h.result.reason === "ALREADY_USED" ? "Sudah dipakai" : "Ditolak"}</span>
                <span className="muted">{h.result.zoneName ?? ""}{h.result.seatLabel ? ` · ${h.result.seatLabel}` : ""}</span>
              </li>
            ))}
          </ol>
        </section>
      )}
    </main>
  );
}
