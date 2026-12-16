import { useEffect, useState } from "react";
import { Link } from "react-router-dom";
import { api } from "../../api/client";
import type { OrganizerEvent } from "../../api/types";
import { EmptyState, PageHeader, SkeletonRows } from "../../components/ui/States";
import { EventStatusBadge } from "../../components/ui/StatusBadge";
import { errorText } from "../../lib/errors";
import { formatDateTime } from "../../lib/format";

/** Daftar event milik Event Partner (FR-03, FR-15). */
export function PartnerEventsPage() {
  const [events, setEvents] = useState<OrganizerEvent[] | null>(null);
  const [error, setError] = useState("");

  useEffect(() => {
    api.organizer.events().then(setEvents).catch((e) => setError(errorText(e, "Gagal memuat event.")));
  }, []);

  return (
    <div className="partner-page">
      <PageHeader title="Event saya" description="Kelola zona, petugas check-in, dan pantau penjualan setiap event." />
      {error && <p className="alert" role="alert">{error}</p>}
      {!events ? (
        !error && <SkeletonRows label="Memuat event" />
      ) : events.length === 0 ? (
        <EmptyState title="Belum ada event" action={<Link className="btn btn--primary" to="/organizer/events/new">Buat event pertama</Link>}>
          Mulai dengan membuat event, lalu tambahkan zona kursi atau zona berdiri dan ajukan ke admin untuk ditinjau.
        </EmptyState>
      ) : (
        <div className="table-wrap">
          <table className="table">
            <thead>
              <tr><th>Event</th><th>Mulai</th><th>Penjualan</th><th>Status</th></tr>
            </thead>
            <tbody>
              {events.map((e) => (
                <tr key={e.id}>
                  <td>
                    <Link className="table__primary" to={`/organizer/events/${e.id}`}>{e.title}</Link>
                    <span className="muted table__sub">{e.venueName}</span>
                  </td>
                  <td>{formatDateTime(e.startAt)}</td>
                  <td>{formatDateTime(e.salesStart)} s.d. {formatDateTime(e.salesEnd)}</td>
                  <td><EventStatusBadge status={e.status} /></td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      )}
    </div>
  );
}
