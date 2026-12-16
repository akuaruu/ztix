import { useCallback, useMemo, useState } from "react";
import { api } from "../../api/client";
import type { CheckInOutcome } from "../../api/types";
import { LiveStatus } from "../../components/ui/LiveStatus";
import { EmptyState, SkeletonRows, UnavailableState } from "../../components/ui/States";
import { CheckInOutcomeBadge, checkInOutcomeLabel } from "../../components/ui/StatusBadge";
import { usePolling } from "../../hooks/usePolling";
import { errorText } from "../../lib/errors";
import { usePartnerEvent } from "./EventLayout";

const INTERVAL = 5_000;
const time = new Intl.DateTimeFormat("id-ID", { hour: "2-digit", minute: "2-digit", second: "2-digit" });

type OutcomeFilter = "ALL" | "VALID" | "REJECTED";

/**
 * Tab Check-in: memantau tiket yang sudah dipindai petugas (UC-13), diperbarui
 * tiap 5 detik. Pindaian yang ditolak ikut tampil agar percobaan memakai QR
 * yang sama dua kali (AC-04) bisa segera terlihat.
 */
export function EventCheckInsPage() {
  const { event } = usePartnerEvent();
  const [filter, setFilter] = useState<OutcomeFilter>("ALL");
  const fetcher = useCallback(() => api.organizer.checkins(event.id), [event.id]);
  const poll = usePolling(fetcher, { interval: INTERVAL });
  const data = poll.data;

  const logs = useMemo(() => {
    const all = data?.logs ?? [];
    if (filter === "VALID") return all.filter((l) => l.outcome === "VALID");
    if (filter === "REJECTED") return all.filter((l) => l.outcome !== "VALID");
    return all;
  }, [data, filter]);

  const byStaff = useMemo(() => {
    const m = new Map<string, { valid: number; rejected: number }>();
    for (const l of data?.logs ?? []) {
      const cur = m.get(l.staffName) ?? { valid: 0, rejected: 0 };
      if (l.outcome === "VALID") cur.valid += 1;
      else cur.rejected += 1;
      m.set(l.staffName, cur);
    }
    return [...m.entries()].sort((a, b) => b[1].valid - a[1].valid);
  }, [data]);

  if (poll.missing) return <UnavailableState what="Monitoring check-in" />;
  if (poll.loading && !data) return <SkeletonRows label="Memuat data check-in" />;
  if (!data) {
    return (
      <div className="alert" role="alert">
        {errorText(poll.error, "Data check-in tidak dapat dimuat.")}{" "}
        <button type="button" className="btn btn--link" onClick={poll.refresh}>Coba lagi</button>
      </div>
    );
  }

  const pct = data.totalTickets > 0 ? Math.round((data.checkedIn / data.totalTickets) * 100) : 0;
  const rejected = data.logs.filter((l) => l.outcome !== "VALID").length;
  const counts: Record<OutcomeFilter, number> = { ALL: data.logs.length, VALID: data.logs.length - rejected, REJECTED: rejected };

  return (
    <div className="partner-stack">
      <section className="panel checkin-progress" aria-labelledby="ci-h">
        <div className="checkin-progress__head">
          <h2 id="ci-h" className="panel__title">Penonton masuk</h2>
          <p className="checkin-progress__count" aria-live="polite">
            <strong>{data.checkedIn}</strong> dari {data.totalTickets} tiket ({pct}%)
          </p>
        </div>
        <meter className="checkin-progress__bar" min={0} max={Math.max(1, data.totalTickets)} value={data.checkedIn} aria-label="Tiket yang sudah check-in" />
        {byStaff.length > 0 && (
          <ul className="checkin-staff">
            {byStaff.map(([name, c]) => (
              <li key={name}><strong>{name}</strong> <span className="muted">{c.valid} valid · {c.rejected} ditolak</span></li>
            ))}
          </ul>
        )}
      </section>

      <div className="tx-toolbar">
        <div className="chips" role="group" aria-label="Saring hasil pindaian">
          {(["ALL", "VALID", "REJECTED"] as const).map((k) => (
            <button key={k} type="button" className="chip" aria-pressed={filter === k} onClick={() => setFilter(k)}>
              {k === "ALL" ? "Semua" : k === "VALID" ? "Valid" : "Ditolak"}
              <span className="chip__count">{counts[k]}</span>
            </button>
          ))}
        </div>
        <LiveStatus lastUpdated={poll.lastUpdated} everySeconds={INTERVAL / 1000} failing={Boolean(poll.error)} onRefresh={poll.refresh} />
      </div>

      {data.logs.length === 0 ? (
        <EmptyState title="Belum ada tiket yang dipindai">
          Pindaian petugas muncul di sini beberapa detik setelah tiket divalidasi di pintu masuk.
        </EmptyState>
      ) : logs.length === 0 ? (
        <EmptyState title={`Tidak ada pindaian ${filter === "VALID" ? "valid" : "yang ditolak"}`} />
      ) : (
        <div className="table-wrap">
          <table className="table">
            <thead>
              <tr><th>Waktu</th><th>Hasil</th><th>Zona dan kursi</th><th>Order</th><th>Petugas</th></tr>
            </thead>
            <tbody>
              {logs.map((l) => (
                <tr key={l.id}>
                  <td className="mono">{time.format(new Date(l.at))}</td>
                  <td><CheckInOutcomeBadge outcome={l.outcome} /></td>
                  <td>{l.zoneName ? <>{l.zoneName}{l.seatLabel && ` · ${l.seatLabel}`}</> : <span className="muted">{reasonFor(l.outcome)}</span>}</td>
                  <td className="mono">{l.orderCode ?? "-"}</td>
                  <td>{l.staffName}</td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      )}
    </div>
  );
}

const reasonFor = (o: CheckInOutcome) => (o === "VALID" ? "" : checkInOutcomeLabel[o]);
