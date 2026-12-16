// Web Worker pembaca QR (UC-13, NFR-07). Dipakai bila browser tidak punya
// BarcodeDetector, misalnya Safari dan semua browser di iPhone serta Firefox.
// Dekode dijalankan di luar thread utama agar pratinjau kamera dan tombol
// tetap responsif di ponsel kelas bawah.
import jsQR from "jsqr";

interface DecodeRequest {
  id: number;
  width: number;
  height: number;
  pixels: ArrayBuffer;
}

const scope = self as unknown as {
  onmessage: ((e: MessageEvent<DecodeRequest>) => void) | null;
  postMessage: (msg: { id: number; text: string | null }) => void;
};

scope.onmessage = (e) => {
  const { id, width, height, pixels } = e.data;
  let text: string | null = null;
  try {
    // QR e-ticket ZTix selalu gelap di atas terang, jadi tidak perlu mencoba
    // versi terbalik. Ini membuat satu bingkai dua kali lebih cepat.
    const code = jsQR(new Uint8ClampedArray(pixels), width, height, { inversionAttempts: "dontInvert" });
    text = code?.data.trim() || null;
  } catch {
    text = null;
  }
  scope.postMessage({ id, text });
};
