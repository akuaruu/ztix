import { useEffect, useMemo, useState, type FormEvent } from "react";
import { useSearchParams } from "react-router-dom";
import { api } from "../../api/client";
import type { EventSummary } from "../../api/types";
import { CategoryBar } from "../../components/CategoryBar";
import { EventCard, EventCardSkeleton } from "../../components/EventCard";
import { SearchIcon } from "../../components/Icons";
import { CATEGORIES, matchesCategory, matchesQuery, sortEvents } from "../../lib/eventUi";

/** Daftar semua event dengan pencarian kata kunci dan filter kategori (FR-06). */
export function EventsPage() {
  const [params, setParams] = useSearchParams();
  const q = params.get("q") ?? "";
  const category = params.get("category") ?? "";
  const [draft, setDraft] = useState(q);
  const [events, setEvents] = useState<EventSummary[] | null>(null);
  const [failed, setFailed] = useState(false);

  useEffect(() => setDraft(q), [q]);
  useEffect(() => {
    api.events().then(setEvents).catch(() => {
      setFailed(true);
      setEvents([]);
    });
  }, []);

  const shown = useMemo(
    () => sortEvents((events ?? []).filter((e) => matchesQuery(e, q) && matchesCategory(e, category))),
    [events, q, category],
  );

  const hrefFor = (slug: string) => {
    const p = new URLSearchParams(params);
    if (slug) p.set("category", slug);
    else p.delete("category");
    const s = p.toString();
    return `/events${s ? `?${s}` : ""}`;
  };

  const submit = (e: FormEvent) => {
    e.preventDefault();
    const p = new URLSearchParams(params);
    if (draft.trim()) p.set("q", draft.trim());
    else p.delete("q");
    setParams(p);
  };

  const categoryName = CATEGORIES.find((c) => c.slug === category)?.label;
  const heading = q ? `Hasil pencarian "${q}"` : categoryName ? `Event ${categoryName}` : "Semua Event";

  return (
    <main className="page page--wide">
      <h1 id="judul-daftar" className="page-title">{heading}</h1>

      <div className="filter-bar">
        <form className="filter-bar__form" role="search" onSubmit={submit}>
          <input type="search" placeholder="Cari judul event atau lokasi" aria-label="Cari event" value={draft} onChange={(e) => setDraft(e.target.value)} />
          <button type="submit" className="btn btn--primary"><SearchIcon /><span>Cari</span></button>
        </form>
        <CategoryBar active={category} hrefFor={hrefFor} />
      </div>

      <section aria-labelledby="judul-daftar">
        {events === null ? (
          <ul className="event-grid">{Array.from({ length: 10 }, (_, i) => <li key={i}><EventCardSkeleton /></li>)}</ul>
        ) : failed ? (
          <p className="alert" role="alert">Daftar event gagal dimuat. Muat ulang halaman untuk mencoba lagi.</p>
        ) : shown.length === 0 ? (
          <div className="empty">
            <p>Tidak ada event yang cocok dengan filter ini.</p>
            {(q || category) && <button type="button" className="btn btn--outline" onClick={() => setParams({})}>Hapus filter</button>}
          </div>
        ) : (
          <ul className="event-grid">{shown.map((e) => <li key={e.id}><EventCard event={e} /></li>)}</ul>
        )}
      </section>
    </main>
  );
}