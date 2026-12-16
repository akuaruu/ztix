import { useEffect, useState } from "react";
import { useSearchParams } from "react-router-dom";
import { api } from "../../api/client";
import type { OrganizerEvent } from "../../api/types";
import { PartnerTransactions } from "../../components/transactions/PartnerTransactions";
import { PageHeader } from "../../components/ui/States";

/** Transaksi semua event milik Event Partner, bisa disaring per event lewat ?event=. */
export function PartnerTransactionsPage() {
  const [params, setParams] = useSearchParams();
  const eventId = params.get("event") ?? "";
  const [events, setEvents] = useState<OrganizerEvent[]>([]);

  useEffect(() => {
    api.organizer.events().then(setEvents).catch(() => setEvents([]));
  }, []);

  const selectEvent = (id: string) => {
    const next = new URLSearchParams(params);
    if (id) next.set("event", id);
    else next.delete("event");
    next.delete("page");
    setParams(next, { replace: true });
  };

  return (
    <div className="partner-page">
      <PageHeader
        title="Transaksi"
        description="Semua pesanan pembeli, dari ditahan sampai lunas, kedaluwarsa, atau gagal."
        actions={
          events.length > 1 && (
            <label className="inline-select">
              <span>Event</span>
              <select value={eventId} onChange={(e) => selectEvent(e.target.value)}>
                <option value="">Semua event</option>
                {events.map((e) => <option key={e.id} value={e.id}>{e.title}</option>)}
              </select>
            </label>
          )
        }
      />
      <PartnerTransactions eventId={eventId || undefined} />
    </div>
  );
}
