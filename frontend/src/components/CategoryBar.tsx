import { Link } from "react-router-dom";
import type { EventSummary } from "../api/types";
import { ALL_CATEGORY, CATEGORIES, matchesCategory } from "../lib/eventUi";

interface BarProps {
  active?: string;
  hrefFor: (slug: string) => string;
}

/** Chip filter kategori (halaman daftar event). Hanya 5 kategori, jadi cukup satu baris yang membungkus. */
export function CategoryBar({ active = "", hrefFor }: BarProps) {
  return (
    <nav className="chips" aria-label="Kategori event">
      {[ALL_CATEGORY, ...CATEGORIES].map((c) => (
        <Link key={c.slug || "semua"} to={hrefFor(c.slug)} className="chip" aria-current={active === c.slug ? "page" : undefined}>
          {c.label}
        </Link>
      ))}
    </nav>
  );
}

/** Ubin kategori di beranda, lengkap dengan jumlah event yang sedang tayang. */
export function CategoryTiles({ events }: { events: EventSummary[] | null }) {
  return (
    <ul className="cat-grid">
      {CATEGORIES.map((c) => {
        const n = events ? events.filter((e) => matchesCategory(e, c.slug)).length : null;
        return (
          <li key={c.slug}>
            <Link to={`/events?category=${c.slug}`} className="cat-tile">
              <span className="cat-tile__name">{c.label}</span>
              <span className="cat-tile__count">{n === null ? "Memuat…" : n === 0 ? "Belum ada event" : `${n} event`}</span>
            </Link>
          </li>
        );
      })}
    </ul>
  );
}