import { useCallback, useEffect, useState } from "react";
import { Link, Outlet, useOutletContext, useParams } from "react-router-dom";
import { api } from "../../api/client";
import type { OrganizerEvent, OrganizerZone } from "../../api/types";
import { ChevronLeftIcon } from "../../components/Icons";
import { SkeletonRows } from "../../components/ui/States";
import { EventStatusBadge } from "../../components/ui/StatusBadge";
import { TabNav } from "../../components/ui/TabNav";
import { errorText } from "../../lib/errors";
import { formatDateTime } from "../../lib/format";

export interface PartnerEventContext {
  event: OrganizerEvent;
  zones: OrganizerZone[];
  reload: () => void;
}

/** Data event dimuat sekali di layout, lalu dibagikan ke semua tab lewat Outlet context. */
export const usePartnerEvent = () => useOutletContext<PartnerEventContext>();

export function EventLayout() {
  const { id = "" } = useParams();
  const [data, setData] = useState<{ event: OrganizerEvent; zones: OrganizerZone[] } | null>(null);
  const [error, setError] = useState("");

  const reload = useCallback(() => {
    api.organizer.event(id).then(setData).catch((e) => setError(errorText(e, "Event tidak ditemukan.")));
  }, [id]);

  useEffect(() => {
    setData(null);
    setError("");
    reload();
  }, [reload]);

  if (!data) {
    return (
      <div className="partner-page">
        {error ? <p className="alert" role="alert">{error}</p> : <SkeletonRows label="Memuat event" />}
      </div>
    );
  }

  const { event } = data;
  const base = `/organizer/events/${event.id}`;

  return (
    <div className="partner-page">
      <Link to="/organizer" className="back-link"><ChevronLeftIcon width={16} height={16} /> Semua event</Link>
      <div className="page-head">
        <div>
          <h1>{event.title}</h1>
          <p className="muted">
            {event.venueName} · {formatDateTime(event.startAt)}
          </p>
        </div>
        <div className="page-head__actions">
          <EventStatusBadge status={event.status} />
          {event.status === "PUBLISHED" && <Link className="btn btn--outline btn--sm" to={`/events/${event.id}`}>Halaman publik</Link>}
        </div>
      </div>
      <TabNav
        label="Bagian event"
        tabs={[
          { to: base, label: "Ringkasan", end: true },
          { to: `${base}/transactions`, label: "Transaksi" },
          { to: `${base}/staff`, label: "Petugas" },
          { to: `${base}/checkins`, label: "Check-in" },
        ]}
      />
      <Outlet context={{ ...data, reload } satisfies PartnerEventContext} />
    </div>
  );
}
