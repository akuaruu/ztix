import { Link } from "react-router-dom";
import type { EventSummary } from "../api/types";
import { formatDayMonth, formatEventCardTime, isSalesClosed } from "../lib/eventUi";
import { formatRupiah } from "../lib/format";
import { ClockIcon, PinIcon, TicketIcon } from "./Icons";

/**
 * Kartu event: banner, judul, lokasi, jam, dan harga termurah. Seluruh kartu
 * bisa diklik lewat tautan di judul (stretched link).
 */
export function EventCard({ event }: { event: EventSummary }) {
  const closed = isSalesClosed(event);
  const price = event.minPrice;
  const { day, month } = formatDayMonth(event.startAt);

  return (
    <article className={`event-card${closed ? " event-card--closed" : ""}`}>
      <div className={`event-card__media${event.imageUrl ? "" : " event-card__media--empty"}`}>
        {event.imageUrl ? (
          <img src={event.imageUrl} alt="" loading="lazy" decoding="async" />
        ) : (
          <TicketIcon width={40} height={40} aria-hidden="true" />
        )}
        <span className="event-card__date" aria-hidden="true"><strong>{day}</strong>{month}</span>
        {closed && <span className="event-card__strip">Penjualan ditutup</span>}
      </div>

      <div className="event-card__body">
        {event.category && <span className="event-card__cat">{event.category}</span>}
        <h3 className="event-card__title">
          <Link className="event-card__link" to={`/events/${event.id}`}>{event.title}</Link>
        </h3>
        <p className="event-card__meta">
          <ClockIcon aria-hidden="true" />
          <time dateTime={event.startAt}>{formatEventCardTime(event.startAt)}</time>
        </p>
        <p className="event-card__meta"><PinIcon aria-hidden="true" /><span>{event.venueName}</span></p>
        <p className="event-card__price">
          {price == null ? "Lihat tiket" : price === 0 ? "Gratis" : <><small>mulai</small> {formatRupiah(price)}</>}
        </p>
      </div>
    </article>
  );
}

export function EventCardSkeleton() {
  return (
    <div className="event-card event-card--skeleton" aria-hidden="true">
      <div className="event-card__media" />
      <div className="event-card__body">
        <span className="skeleton-line" />
        <span className="skeleton-line skeleton-line--short" />
        <span className="skeleton-line skeleton-line--short" />
      </div>
    </div>
  );
}
