import { useId, useRef, useState } from "react";
import { api } from "../../api/client";
import { errorText } from "../../lib/errors";

// Kriteria sama dengan backend (internal/event/media.go). Server tetap
// memeriksa ulang dan menyimpan ulang gambar, jadi pemeriksaan di sini hanya
// agar penyelenggara langsung tahu masalahnya sebelum mengunggah.
const BANNER = { minW: 1200, minH: 600, minRatio: 1.5, maxRatio: 2.2, maxBytes: 600 * 1024, targetW: 1600 };
const VENUE_MAP = { minLong: 1000, minShort: 400, maxBytes: 2 * 1024 * 1024, targetLong: 3000 };
const JPEG_QUALITIES = [0.85, 0.75, 0.62];

interface Prepared {
  /** data:image/...;base64,... untuk pratinjau. CSP mengizinkan data:, tidak blob:. */
  dataUrl: string;
  base64: string;
  width: number;
  height: number;
  /** Banner dipotong agar rasionya masuk batas. */
  cropped?: boolean;
}

async function readBitmap(file: File): Promise<ImageBitmap> {
  if (file.type !== "image/jpeg" && file.type !== "image/png") {
    throw new Error("Pilih gambar JPEG atau PNG.");
  }
  try {
    return await createImageBitmap(file);
  } catch {
    throw new Error("Gambar tidak bisa dibaca. Coba simpan ulang sebagai JPEG atau PNG.");
  }
}

/** Menggambar bagian sumber (sx, sy, sw, sh) ke kanvas berukuran w×h berlatar putih. */
function draw(bitmap: ImageBitmap, sx: number, sy: number, sw: number, sh: number, w: number, h: number) {
  const canvas = document.createElement("canvas");
  canvas.width = w;
  canvas.height = h;
  const ctx = canvas.getContext("2d");
  if (!ctx) throw new Error("Browser tidak mendukung pengolahan gambar.");
  // Latar putih agar bagian transparan PNG tidak menjadi hitam.
  ctx.fillStyle = "#fff";
  ctx.fillRect(0, 0, w, h);
  ctx.drawImage(bitmap, sx, sy, sw, sh, 0, 0, w, h);
  return canvas;
}

function encode(canvas: HTMLCanvasElement, type: "image/jpeg" | "image/png", maxBytes: number, q?: number) {
  const dataUrl = canvas.toDataURL(type, q);
  const base64 = dataUrl.slice(dataUrl.indexOf(",") + 1);
  return (base64.length * 3) / 4 <= maxBytes ? { dataUrl, base64 } : null;
}

/**
 * Banner: dipotong di tengah bila rasionya di luar 3:2 sampai 11:5 (gambar
 * persegi menjadi 16:10, sama dengan kartu event), lalu diperkecil ke lebar
 * 1600 px dalam format JPEG.
 */
async function prepareBanner(file: File): Promise<Prepared> {
  const bitmap = await readBitmap(file);
  try {
    let sx = 0, sy = 0, sw = bitmap.width, sh = bitmap.height;
    const ratio = sw / sh;
    if (ratio < BANNER.minRatio) {
      sh = Math.round(sw / 1.6);
      sy = Math.round((bitmap.height - sh) / 2);
    } else if (ratio > BANNER.maxRatio) {
      sw = Math.round(sh * BANNER.maxRatio);
      sx = Math.round((bitmap.width - sw) / 2);
    }
    if (sw < BANNER.minW || sh < BANNER.minH) {
      throw new Error(
        `Gambar terlalu kecil (${bitmap.width}×${bitmap.height}). Banner minimal ${BANNER.minW}×${BANNER.minH} piksel setelah dipotong ke rasio lebar.`,
      );
    }
    const scale = Math.min(1, BANNER.targetW / sw);
    const width = Math.round(sw * scale);
    const height = Math.round(sh * scale);
    const canvas = draw(bitmap, sx, sy, sw, sh, width, height);
    for (const q of JPEG_QUALITIES) {
      const out = encode(canvas, "image/jpeg", BANNER.maxBytes, q);
      if (out) return { ...out, width, height, cropped: sw !== bitmap.width || sh !== bitmap.height };
    }
    throw new Error("Gambar masih lebih dari 600 KB setelah dikompres. Coba gambar yang lebih sederhana.");
  } finally {
    bitmap.close();
  }
}

/**
 * Denah: tidak dipotong. Sisi terpanjang diperkecil ke 3000 px. PNG tetap PNG
 * agar garis dan tulisan zona tetap tajam, kecuali ukurannya melebihi 2 MB.
 */
async function prepareVenueMap(file: File): Promise<Prepared> {
  const bitmap = await readBitmap(file);
  try {
    const long = Math.max(bitmap.width, bitmap.height);
    const short = Math.min(bitmap.width, bitmap.height);
    if (long < VENUE_MAP.minLong || short < VENUE_MAP.minShort) {
      throw new Error(
        `Denah terlalu kecil (${bitmap.width}×${bitmap.height}). Sisi terpanjang minimal ${VENUE_MAP.minLong} piksel dan sisi terpendek minimal ${VENUE_MAP.minShort} piksel agar nama zona terbaca.`,
      );
    }
    const scale = Math.min(1, VENUE_MAP.targetLong / long);
    const width = Math.round(bitmap.width * scale);
    const height = Math.round(bitmap.height * scale);
    const canvas = draw(bitmap, 0, 0, bitmap.width, bitmap.height, width, height);
    if (file.type === "image/png") {
      const out = encode(canvas, "image/png", VENUE_MAP.maxBytes);
      if (out) return { ...out, width, height };
    }
    for (const q of JPEG_QUALITIES) {
      const out = encode(canvas, "image/jpeg", VENUE_MAP.maxBytes, q);
      if (out) return { ...out, width, height };
    }
    throw new Error("Denah masih lebih dari 2 MB setelah dikompres. Coba ekspor ulang dengan resolusi lebih kecil.");
  } finally {
    bitmap.close();
  }
}

interface Kind {
  title: string;
  help: string;
  emptyText: string;
  currentAlt: string;
  savedMsg: string;
  removedMsg: string;
  saveLabel: string;
  removeLabel: string;
  frameClass: string;
  prepare: (f: File) => Promise<Prepared>;
  save: (eventId: string, base64: string) => Promise<unknown>;
  remove: (eventId: string) => Promise<void>;
  /** Hal yang wajib dicentang sebelum gambar boleh disimpan. */
  checklist?: string[];
}

const KINDS: Record<"banner" | "venueMap", Kind> = {
  banner: {
    title: "Banner event",
    help: `JPEG atau PNG, minimal ${BANNER.minW}×${BANNER.minH} piksel. Rasio 16:10 paling pas untuk kartu event; gambar yang terlalu tinggi atau terlalu lebar dipotong di tengah, lalu diperkecil otomatis sebelum diunggah.`,
    emptyText: "Belum ada banner",
    currentAlt: "Banner event saat ini",
    savedMsg: "Banner tersimpan dan langsung dipakai di kartu event.",
    removedMsg: "Banner dihapus. Kartu event memakai gambar bawaan.",
    saveLabel: "Simpan banner",
    removeLabel: "Hapus banner",
    frameClass: "",
    prepare: prepareBanner,
    save: (id, b64) => api.organizer.setBanner(id, b64),
    remove: (id) => api.organizer.deleteBanner(id),
  },
  venueMap: {
    title: "Denah venue",
    help: `JPEG atau PNG, sisi terpanjang minimal ${VENUE_MAP.minLong} piksel, maksimal 2 MB. Denah tampil di halaman event agar pembeli bisa memilih zona.`,
    emptyText: "Belum ada denah",
    currentAlt: "Denah venue saat ini",
    savedMsg: "Denah tersimpan dan tampil di halaman event.",
    removedMsg: "Denah dihapus dari halaman event.",
    saveLabel: "Simpan denah",
    removeLabel: "Hapus denah",
    frameClass: " media-upload__frame--map",
    prepare: prepareVenueMap,
    save: (id, b64) => api.organizer.setVenueMap(id, b64),
    remove: (id) => api.organizer.deleteVenueMap(id),
    checklist: [
      "Posisi panggung terlihat jelas",
      "Setiap zona diberi nama yang sama dengan nama zona di ZTix",
      "Pintu masuk dan keluar ditandai",
    ],
  },
};

function MediaUploader({ kind, eventId, imageUrl, onChange }: { kind: Kind; eventId: string; imageUrl?: string; onChange: () => void }) {
  const inputId = useId();
  const helpId = useId();
  const input = useRef<HTMLInputElement>(null);
  const [preview, setPreview] = useState<Prepared | null>(null);
  const [checked, setChecked] = useState<boolean[]>([]);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const [msg, setMsg] = useState("");

  const shown = preview?.dataUrl ?? imageUrl;
  const list = kind.checklist ?? [];
  const allChecked = list.every((_, i) => checked[i]);

  const pick = async (file: File | undefined) => {
    setError("");
    setMsg("");
    if (!file) return;
    try {
      setPreview(await kind.prepare(file));
      setChecked([]);
    } catch (e) {
      setPreview(null);
      setError(e instanceof Error ? e.message : "Gambar tidak bisa diproses.");
    } finally {
      if (input.current) input.current.value = "";
    }
  };

  const save = async () => {
    if (!preview || !allChecked) return;
    setBusy(true);
    setError("");
    try {
      await kind.save(eventId, preview.base64);
      setPreview(null);
      setMsg(kind.savedMsg);
      onChange();
    } catch (e) {
      setError(errorText(e, "Gambar gagal diunggah. Coba lagi."));
    } finally {
      setBusy(false);
    }
  };

  const remove = async () => {
    setBusy(true);
    setError("");
    try {
      await kind.remove(eventId);
      setMsg(kind.removedMsg);
      onChange();
    } catch (e) {
      setError(errorText(e, "Gambar gagal dihapus. Coba lagi."));
    } finally {
      setBusy(false);
    }
  };

  return (
    <section className="banner-upload" aria-labelledby={`${inputId}-h`}>
      <div className="section-head">
        <h2 id={`${inputId}-h`} className="section-title">{kind.title}</h2>
      </div>
      <div className="banner-upload__body">
        <div className={`banner-upload__frame${shown ? "" : " banner-upload__frame--empty"}${kind.frameClass}`}>
          {shown ? (
            <img src={shown} alt={preview ? `Pratinjau ${kind.title.toLowerCase()} baru` : kind.currentAlt} />
          ) : (
            <span>{kind.emptyText}</span>
          )}
        </div>
        <div className="banner-upload__side">
          <p id={helpId} className="field-help">{kind.help}</p>
          {preview && (
            <p className="muted banner-upload__dim">
              Hasil kompresi {preview.width}×{preview.height} piksel{preview.cropped ? ", dipotong di bagian tengah" : ""}
            </p>
          )}
          {preview && list.length > 0 && (
            <fieldset className="media-upload__checklist">
              <legend>Pastikan denah memuat:</legend>
              {list.map((item, i) => (
                <label key={item} className="prep-confirm">
                  <input
                    type="checkbox"
                    checked={Boolean(checked[i])}
                    onChange={(e) => setChecked((cur) => {
                      const next = [...cur];
                      next[i] = e.target.checked;
                      return next;
                    })}
                  />
                  <span>{item}</span>
                </label>
              ))}
            </fieldset>
          )}
          <div className="banner-upload__actions">
            {/* Input asli disembunyikan secara visual tetapi tetap bisa difokus; fokusnya ditampilkan pada label. */}
            <input
              ref={input}
              id={inputId}
              type="file"
              accept="image/jpeg,image/png"
              className="visually-hidden banner-upload__input"
              aria-describedby={helpId}
              disabled={busy}
              onChange={(e) => pick(e.target.files?.[0])}
            />
            <label htmlFor={inputId} className="btn btn--outline btn--sm banner-upload__pick">
              {imageUrl || preview ? "Pilih gambar lain" : "Pilih gambar"}
            </label>
            {preview && (
              <>
                <button type="button" className="btn btn--primary btn--sm" onClick={save} disabled={busy || !allChecked}>
                  {busy ? "Mengunggah…" : kind.saveLabel}
                </button>
                <button type="button" className="btn btn--link btn--sm" onClick={() => setPreview(null)} disabled={busy}>
                  Batal
                </button>
              </>
            )}
            {!preview && imageUrl && (
              <button type="button" className="btn btn--link btn--sm" onClick={remove} disabled={busy}>
                {kind.removeLabel}
              </button>
            )}
          </div>
          {preview && !allChecked && <p className="muted">Centang semua poin di atas untuk menyimpan denah.</p>}
          {error && <p className="field-error" role="alert">{error}</p>}
          {msg && !error && <p className="muted" role="status">{msg}</p>}
        </div>
      </div>
    </section>
  );
}

/** Unggah, ganti, dan hapus banner event (kartu event dan halaman detail). */
export function BannerUploader(props: { eventId: string; imageUrl?: string; onChange: () => void }) {
  return <MediaUploader kind={KINDS.banner} {...props} />;
}

/** Unggah, ganti, dan hapus denah venue yang tampil di halaman event. */
export function VenueMapUploader(props: { eventId: string; imageUrl?: string; onChange: () => void }) {
  return <MediaUploader kind={KINDS.venueMap} {...props} />;
}
