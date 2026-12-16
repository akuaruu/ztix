// Pembaca QR dari bingkai video kamera, untuk pemindai petugas check-in (UC-13).
//
// Urutan pilihan:
// 1. BarcodeDetector bawaan browser (Chrome dan Edge di Android) bila mendukung
//    format qr_code. Paling cepat karena memakai dekoder sistem.
// 2. jsQR di Web Worker untuk browser lain, terutama Safari dan semua browser
//    di iPhone yang tidak punya BarcodeDetector. Modulnya dimuat hanya saat
//    dibutuhkan agar halaman lain tidak ikut memuatnya.
// 3. jsQR di thread utama bila Worker gagal dibuat.
//
// Gambar tidak pernah dikirim ke server. Hanya teks QR yang terbaca yang
// diteruskan ke POST /api/checkin.

export interface QrDecoder {
  readonly kind: "native" | "worker" | "main";
  /** Mengembalikan isi QR pada bingkai saat ini, atau null bila tidak ada. */
  decode(video: HTMLVideoElement): Promise<string | null>;
  close(): void;
}

interface DetectedBarcode { rawValue: string }
interface BarcodeDetectorLike { detect(source: CanvasImageSource): Promise<DetectedBarcode[]> }
interface BarcodeDetectorCtor {
  new (options?: { formats?: string[] }): BarcodeDetectorLike;
  getSupportedFormats?: () => Promise<string[]>;
}

/** Bagian tengah video yang dibaca, sesuai bingkai bidik di layar. */
const CROP = 0.85;
/** Sisi terpanjang gambar yang didekode. Cukup untuk QR di layar ponsel dari jarak 15–40 cm. */
const MAX_SIDE = 720;

async function nativeDecoder(): Promise<QrDecoder | null> {
  const Ctor = (globalThis as unknown as { BarcodeDetector?: BarcodeDetectorCtor }).BarcodeDetector;
  if (!Ctor) return null;
  try {
    const formats = (await Ctor.getSupportedFormats?.()) ?? ["qr_code"];
    if (!formats.includes("qr_code")) return null;
    const detector = new Ctor({ formats: ["qr_code"] });
    return {
      kind: "native",
      async decode(video) {
        const codes = await detector.detect(video);
        return codes[0]?.rawValue?.trim() || null;
      },
      close() {},
    };
  } catch {
    return null;
  }
}

/** Mengambil potongan tengah bingkai video sebagai piksel RGBA. */
function frameGrabber() {
  const canvas = document.createElement("canvas");
  const ctx = canvas.getContext("2d", { willReadFrequently: true });
  return (video: HTMLVideoElement): ImageData | null => {
    const vw = video.videoWidth;
    const vh = video.videoHeight;
    if (!ctx || !vw || !vh) return null;
    const side = Math.min(vw, vh) * CROP;
    const out = Math.min(MAX_SIDE, Math.round(side));
    if (canvas.width !== out) {
      canvas.width = out;
      canvas.height = out;
    }
    ctx.drawImage(video, (vw - side) / 2, (vh - side) / 2, side, side, 0, 0, out, out);
    return ctx.getImageData(0, 0, out, out);
  };
}

async function mainThreadDecoder(): Promise<QrDecoder> {
  const { default: jsQR } = await import("jsqr");
  const grab = frameGrabber();
  return {
    kind: "main",
    async decode(video) {
      const img = grab(video);
      if (!img) return null;
      return jsQR(img.data, img.width, img.height, { inversionAttempts: "dontInvert" })?.data.trim() || null;
    },
    close() {},
  };
}

function workerDecoder(): QrDecoder | null {
  let worker: Worker;
  try {
    worker = new Worker(new URL("./qrWorker.ts", import.meta.url), { type: "module" });
  } catch {
    return null;
  }
  const grab = frameGrabber();
  const pending = new Map<number, (text: string | null) => void>();
  let seq = 0;
  let broken = false;
  let fallback: Promise<QrDecoder> | null = null;

  worker.onmessage = (e: MessageEvent<{ id: number; text: string | null }>) => {
    pending.get(e.data.id)?.(e.data.text);
    pending.delete(e.data.id);
  };
  worker.onerror = () => {
    // Worker tidak bisa dimuat (misalnya browser lama). Lanjutkan di thread utama.
    broken = true;
    pending.forEach((resolve) => resolve(null));
    pending.clear();
  };

  return {
    kind: "worker",
    async decode(video) {
      if (broken) {
        fallback ??= mainThreadDecoder();
        return (await fallback).decode(video);
      }
      const img = grab(video);
      if (!img) return null;
      const id = ++seq;
      return new Promise<string | null>((resolve) => {
        pending.set(id, resolve);
        const pixels = img.data.buffer;
        worker.postMessage({ id, width: img.width, height: img.height, pixels }, [pixels]);
      });
    },
    close() {
      pending.forEach((resolve) => resolve(null));
      pending.clear();
      worker.terminate();
    },
  };
}

export async function createQrDecoder(): Promise<QrDecoder> {
  return (await nativeDecoder()) ?? workerDecoder() ?? mainThreadDecoder();
}
