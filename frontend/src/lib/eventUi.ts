import type { EventSummary } from "../api/types";

export interface Category {
  slug: string;
  label: string;
  /** Kata kunci untuk mencocokkan judul event selama backend belum mengirim field `category`. */
  keywords: string[];
}

export const ALL_CATEGORY: Category = { slug: "", label: "Semua", keywords: [] };

export const CATEGORIES: Category[] = [
  { slug: "workshop", label: "Workshop", keywords: ["workshop", "lokakarya"] },
  { slug: "seminar", label: "Seminar", keywords: ["seminar", "webinar", "talk"] },
  { slug: "festival", label: "Festival", keywords: ["festival", "fest"] },
  { slug: "konser", label: "Konser", keywords: ["konser", "concert"] },
  { slug: "symphony", label: "Symphony", keywords: ["symphony", "simfoni", "orkestra", "orchestra"] },
];

export const slugify = (s: string) => s.toLowerCase().replace(/[^a-z0-9]+/g, "-").replace(/^-|-$/g, "");

/**
 * Pakai field `category` dari backend kalau ada. Selama backend belum mengirimnya,
 * fallback-nya mencocokkan kata kunci kategori ke judul event.
 */
export function matchesCategory(e: EventSummary, slug: string): boolean {
  if (!slug) return true;
  const cat = CATEGORIES.find((c) => c.slug === slug);
  if (!cat) return true;
  if (e.category) return slugify(e.category) === slug;
  const title = e.title.toLowerCase();
  return cat.keywords.some((k) => title.includes(k));
}

export function matchesQuery(e: EventSummary, q: string): boolean {
  const needle = q.trim().toLowerCase();
  if (!needle) return true;
  return e.title.toLowerCase().includes(needle) || e.venueName.toLowerCase().includes(needle);
}

export const isSalesClosed = (e: EventSummary, now = Date.now()) => Date.parse(e.salesEnd) < now;
export const isSalesStarted = (e: EventSummary, now = Date.now()) => Date.parse(e.salesStart) <= now;

/** Menentukan kategori event dari field `category` atau pencocokan kata kunci judul. */
export function resolveCategory(e: EventSummary): Category | null {
  if (e.category) {
    const slug = slugify(e.category);
    return CATEGORIES.find((c) => c.slug === slug) ?? { slug, label: e.category, keywords: [] };
  }
  const title = e.title.toLowerCase();
  return CATEGORIES.find((c) => c.keywords.some((k) => title.includes(k))) ?? null;
}

/**
 * Waktu event selalu ditampilkan dalam WIB, bukan zona waktu perangkat, agar
 * label "WIB" benar walau pembeli membuka dari zona lain.
 */
const EVENT_TZ = "Asia/Jakarta";

const fullDayDate = new Intl.DateTimeFormat("id-ID", {
  weekday: "long",
  day: "numeric",
  month: "short",
  year: "numeric",
  timeZone: EVENT_TZ,
});
const timeOnly = new Intl.DateTimeFormat("id-ID", { hour: "2-digit", minute: "2-digit", timeZone: EVENT_TZ });
const cardDate = new Intl.DateTimeFormat("id-ID", { weekday: "short", day: "numeric", month: "short", timeZone: EVENT_TZ });

export const formatEventDateHeading = (iso: string) => fullDayDate.format(new Date(iso));
export const formatEventTime = (iso: string) => `${timeOnly.format(new Date(iso))} WIB`;
/** Untuk kartu event, contoh "Sab, 14 Feb · 19.00 WIB". */
export const formatEventCardTime = (iso: string) => `${cardDate.format(new Date(iso))} · ${formatEventTime(iso)}`;

/** Event yang masih dijual tampil dulu (terdekat di atas), yang sudah tutup di bawah. */
export function sortEvents(list: EventSummary[]): EventSummary[] {
  const now = Date.now();
  return [...list].sort((a, b) => {
    const ca = isSalesClosed(a, now);
    const cb = isSalesClosed(b, now);
    if (ca !== cb) return ca ? 1 : -1;
    const d = Date.parse(a.startAt) - Date.parse(b.startAt);
    return ca ? -d : d;
  });
}

const shortDate = new Intl.DateTimeFormat("id-ID", { day: "numeric", month: "short", year: "numeric" });
export const formatShortDate = (iso: string) => shortDate.format(new Date(iso));

const dayOnly = new Intl.DateTimeFormat("id-ID", { day: "numeric", timeZone: EVENT_TZ });
const monthShort = new Intl.DateTimeFormat("id-ID", { month: "short", timeZone: EVENT_TZ });
/** Untuk lencana tanggal di kartu event, contoh { day: "20", month: "Des" }. */
export function formatDayMonth(iso: string) {
  const d = new Date(iso);
  return { day: dayOnly.format(d), month: monthShort.format(d) };
}