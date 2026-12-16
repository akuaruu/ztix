import { useEffect, useRef, useState, type ReactNode } from "react";
import { createQrDecoder, type QrDecoder } from "../../lib/qr/decoder";
import { FlashlightIcon, RefreshIcon, SwitchCameraIcon } from "../Icons";

export type CameraSupport = "ok" | "insecure" | "unsupported";

/**
 * Kamera hanya bisa dibuka di halaman https (atau localhost) dan di browser yang
 * menyediakan getUserMedia. Pembaca QR-nya selalu tersedia: BarcodeDetector di
 * Android, jsQR di iPhone dan browser lain.
 */
export function cameraSupport(): CameraSupport {
  if (typeof window === "undefined") return "unsupported";
  if (!window.isSecureContext) return "insecure";
  // mediaDevices tidak ada di browser lama dan sebagian browser bawaan aplikasi.
  return typeof navigator.mediaDevices?.getUserMedia === "function" ? "ok" : "unsupported";
}

/** Jeda antarbingkai yang dibaca. Sekitar 6 bingkai per detik sudah terasa instan tanpa menguras baterai. */
const SCAN_GAP = 150;

type Problem = { title: string; detail: string; retry: boolean };

const supportProblem: Record<Exclude<CameraSupport, "ok">, Problem> = {
  insecure: {
    title: "Kamera butuh koneksi aman",
    detail: "Browser hanya mengizinkan kamera di alamat https. Buka halaman petugas dari alamat https ZTix, atau pakai Ketik kode.",
    retry: false,
  },
  unsupported: {
    title: "Browser ini tidak bisa membuka kamera",
    detail: "Buka tautan petugas di Chrome (Android) atau Safari (iPhone), bukan dari browser bawaan aplikasi chat. Sementara itu, pakai Ketik kode.",
    retry: false,
  },
};

function cameraProblem(e: unknown): Problem {
  const name = e instanceof DOMException || e instanceof Error ? e.name : "";
  switch (name) {
    case "NotAllowedError":
    case "SecurityError":
      return {
        title: "Izin kamera ditolak",
        detail: "iPhone: buka Pengaturan › Safari › Kamera › Izinkan. Android: ketuk ikon di kiri alamat › Izin › Kamera › Izinkan. Setelah itu tekan Coba lagi.",
        retry: true,
      };
    case "NotFoundError":
    case "OverconstrainedError":
      return { title: "Kamera tidak ditemukan", detail: "Perangkat ini tidak punya kamera yang bisa dipakai. Pakai Ketik kode.", retry: true };
    case "NotReadableError":
    case "AbortError":
      return { title: "Kamera sedang dipakai", detail: "Tutup aplikasi lain yang memakai kamera, misalnya kamera bawaan atau panggilan video, lalu tekan Coba lagi.", retry: true };
    default:
      return { title: "Kamera tidak dapat dibuka", detail: "Tekan Coba lagi, atau pakai Ketik kode.", retry: true };
  }
}

type TorchTrack = Omit<MediaStreamTrack, "getCapabilities"> & { getCapabilities?: () => MediaTrackCapabilities & { torch?: boolean } };

async function openCamera(deviceId: string): Promise<MediaStream> {
  const size = { width: { ideal: 1280 }, height: { ideal: 720 } };
  const video: MediaTrackConstraints = deviceId
    ? { deviceId: { exact: deviceId }, ...size }
    : { facingMode: { ideal: "environment" }, ...size };
  try {
    return await navigator.mediaDevices.getUserMedia({ video, audio: false });
  } catch (e) {
    // Beberapa perangkat menolak resolusi atau kamera yang diminta. Coba kamera apa saja.
    if (e instanceof DOMException && (e.name === "OverconstrainedError" || e.name === "NotFoundError") && !deviceId) {
      return navigator.mediaDevices.getUserMedia({ video: true, audio: false });
    }
    throw e;
  }
}

interface Props {
  /** false untuk menjeda pembacaan, misalnya saat hasil sedang ditampilkan. Kamera tetap menyala. */
  active: boolean;
  onDetect: (value: string) => void;
  /** Lapisan di atas pratinjau, misalnya status memproses dan hasil. Kamera tetap menyala di belakangnya. */
  children?: ReactNode;
}

/**
 * Pratinjau kamera belakang yang memanggil onDetect setiap kali QR terbaca.
 * Bekerja di Android (Chrome, Edge, Samsung Internet, Firefox) dan iPhone
 * (Safari, Chrome, dan browser lain yang memakai WebKit).
 */
export function QrScanner({ active, onDetect, children }: Props) {
  const video = useRef<HTMLVideoElement>(null);
  const onDetectRef = useRef(onDetect);
  onDetectRef.current = onDetect;
  const activeRef = useRef(active);
  activeRef.current = active;
  const decoderRef = useRef<Promise<QrDecoder> | null>(null);
  const trackRef = useRef<TorchTrack | null>(null);

  const support = cameraSupport();
  const [problem, setProblem] = useState<Problem | null>(support === "ok" ? null : supportProblem[support]);
  const [starting, setStarting] = useState(true);
  const [attempt, setAttempt] = useState(0);
  const [hidden, setHidden] = useState(() => typeof document !== "undefined" && document.hidden);
  const [cameras, setCameras] = useState<string[]>([]);
  const [deviceId, setDeviceId] = useState("");
  const [torchAvailable, setTorchAvailable] = useState(false);
  const [torchOn, setTorchOn] = useState(false);
  // Webcam laptop dan kamera depan dicerminkan seperti kaca agar mudah mengarahkan QR.
  // Hanya tampilan yang dibalik; bingkai yang dibaca dekoder tetap asli.
  const [mirrored, setMirrored] = useState(false);

  // Dekoder dibuat sekali dan ditutup saat halaman ditinggalkan.
  useEffect(() => {
    decoderRef.current = createQrDecoder();
    return () => {
      decoderRef.current?.then((d) => d.close()).catch(() => undefined);
      decoderRef.current = null;
    };
  }, []);

  // Kamera dimatikan saat aplikasi ke latar belakang atau layar terkunci, lalu
  // dinyalakan lagi saat kembali. iOS menghentikan stream di latar belakang dan
  // tidak selalu melanjutkannya sendiri.
  useEffect(() => {
    const onVisibility = () => setHidden(document.hidden);
    document.addEventListener("visibilitychange", onVisibility);
    return () => document.removeEventListener("visibilitychange", onVisibility);
  }, []);

  useEffect(() => {
    if (support !== "ok" || hidden) return;
    let cancelled = false;
    let stream: MediaStream | null = null;
    let timer: ReturnType<typeof setTimeout> | undefined;

    const stop = () => {
      if (timer) clearTimeout(timer);
      stream?.getTracks().forEach((t) => t.stop());
      stream = null;
      trackRef.current = null;
      if (video.current) video.current.srcObject = null;
    };

    const scan = async () => {
      const v = video.current;
      if (cancelled || !v) return;
      if (activeRef.current && v.readyState >= 2 && decoderRef.current) {
        try {
          const text = await (await decoderRef.current).decode(v);
          if (text && !cancelled && activeRef.current) onDetectRef.current(text);
        } catch {
          // Bingkai gagal dibaca; coba lagi di putaran berikutnya.
        }
      }
      if (!cancelled) timer = setTimeout(scan, SCAN_GAP);
    };

    setStarting(true);
    setProblem(null);
    setTorchOn(false);
    openCamera(deviceId)
      .then(async (s) => {
        if (cancelled) return s.getTracks().forEach((t) => t.stop());
        stream = s;
        const v = video.current;
        if (!v) return;
        v.srcObject = s;
        // iOS butuh muted dan playsinline agar video bisa diputar tanpa layar penuh.
        await v.play().catch(() => undefined);
        if (cancelled) return;

        const track = s.getVideoTracks()[0] as TorchTrack | undefined;
        trackRef.current = track ?? null;
        track?.addEventListener("ended", () => {
          if (cancelled) return;
          setProblem({ title: "Kamera terputus", detail: "Kamera berhenti, misalnya karena dipakai aplikasi lain. Tekan Coba lagi.", retry: true });
        });
        setTorchAvailable(Boolean(track?.getCapabilities?.().torch));
        setMirrored(track?.getSettings().facingMode !== "environment");

        // Label dan jumlah kamera baru tersedia setelah izin diberikan.
        const devices = await navigator.mediaDevices.enumerateDevices().catch(() => []);
        if (!cancelled) setCameras(devices.filter((d) => d.kind === "videoinput" && d.deviceId).map((d) => d.deviceId));

        setStarting(false);
        scan();
      })
      .catch((e: unknown) => {
        if (cancelled) return;
        setStarting(false);
        setProblem(cameraProblem(e));
      });

    return () => {
      cancelled = true;
      stop();
    };
  }, [support, hidden, deviceId, attempt]);

  const toggleTorch = async () => {
    const track = trackRef.current;
    if (!track) return;
    const next = !torchOn;
    try {
      await track.applyConstraints({ advanced: [{ torch: next } as MediaTrackConstraintSet] });
      setTorchOn(next);
    } catch {
      setTorchAvailable(false);
    }
  };

  const switchCamera = () => {
    if (cameras.length < 2) return;
    const current = deviceId || trackRef.current?.getSettings().deviceId || "";
    const i = cameras.indexOf(current);
    setDeviceId(cameras[(i + 1) % cameras.length] ?? "");
  };

  if (problem) {
    return (
      <div className="scanner-problem" role="alert">
        <p className="scanner-problem__title">{problem.title}</p>
        <p>{problem.detail}</p>
        {problem.retry && (
          <button type="button" className="btn btn--outline btn--sm" onClick={() => setAttempt((n) => n + 1)}>
            <RefreshIcon width={16} height={16} /> Coba lagi
          </button>
        )}
      </div>
    );
  }

  return (
    <div className={`scanner${active && !starting ? "" : " scanner--paused"}`}>
      <video
        ref={video}
        className={`scanner__video${mirrored ? " scanner__video--mirror" : ""}`}
        autoPlay
        muted
        playsInline
        disablePictureInPicture
        aria-label="Pratinjau kamera untuk memindai QR e-ticket"
      />
      <span className="scanner__frame" aria-hidden="true" />
      {children}
      {(torchAvailable || cameras.length > 1) && (
        <div className="scanner__tools">
          {torchAvailable && (
            <button type="button" className="scanner__tool" aria-pressed={torchOn} aria-label={torchOn ? "Matikan senter" : "Nyalakan senter"} onClick={toggleTorch}>
              <FlashlightIcon />
            </button>
          )}
          {cameras.length > 1 && (
            <button type="button" className="scanner__tool" aria-label="Ganti kamera" onClick={switchCamera}>
              <SwitchCameraIcon />
            </button>
          )}
        </div>
      )}
      <p className="scanner__hint" aria-live="polite">
        {starting ? "Membuka kamera…" : active ? "Arahkan QR e-ticket ke dalam bingkai" : "Membaca hasil…"}
      </p>
    </div>
  );
}
