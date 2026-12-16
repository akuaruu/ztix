import { useEffect, useState } from "react";
import { api } from "../../api/client";
import type { ZoneStats } from "../../api/types";
import { BannerUploader, VenueMapUploader } from "../../components/partner/MediaUploader";
import { AddSeatedZone, AddStandingZone, BlockSeats } from "../../components/partner/ZonePanels";
import { ConfirmModal } from "../../components/ui/ConfirmModal";
import { formatRupiah } from "../../lib/format";
import { usePartnerEvent } from "./EventLayout";

/** Tab Ringkasan: zona dan penjualan (FR-15), tambah zona (FR-04), blokir kursi (AS-08), ajukan review. */
export function EventOverviewPage() {
  const { event, zones, reload } = usePartnerEvent();
  const [stats, setStats] = useState<ZoneStats[]>([]);
  const [confirmSubmit, setConfirmSubmit] = useState(false);
  const [msg, setMsg] = useState("");
  const editable = event.status === "DRAFT";
  const seated = zones.filter((z) => z.type === "SEATED");
  const cap = event.venueCapacity;
  const used = event.capacityUsed ?? 0;
  const remaining = cap === null ? null : Math.max(cap - used, 0);

  useEffect(() => {
    api.organizer.stats(event.id).then(setStats).catch(() => setStats([]));
  }, [event.id, zones]);

  return (
    <div className="partner-stack">
      {msg && <p className="notice" role="status">{msg}</p>}
      {event.layoutLocked && (
        <p className="notice">Layout terkunci karena tiket sudah terjual (AS-08). Kamu masih bisa memblokir kursi yang belum terjual.</p>
      )}

      <section aria-labelledby="zona-h">
        <div className="section-head">
          <h2 id="zona-h" className="section-title">Zona dan penjualan</h2>
          <span className="muted">
            Tiket ditahan {event.holdMinutes} menit · maks {event.maxTicketsPerOrder} tiket per order
            {cap !== null && <> · kapasitas venue <span className="num">{used.toLocaleString("id-ID")} dari {cap.toLocaleString("id-ID")}</span> orang terpakai</>}
          </span>
        </div>
        {zones.length === 0 ? (
          <p className="muted">Belum ada zona. Tambahkan zona kursi atau zona berdiri sebelum mengajukan event.</p>
        ) : (
          <div className="table-wrap">
            <table className="table">
              <thead><tr><th>Zona</th><th>Jenis</th><th>Harga</th><th className="num">Terjual</th><th className="num">Ditahan</th><th className="num">Kapasitas</th><th className="num">Pendapatan</th></tr></thead>
              <tbody>
                {zones.map((z) => {
                  const st = stats.find((s) => s.zoneId === z.id);
                  return (
                    <tr key={z.id}>
                      <td>{z.name}</td>
                      <td>{z.type === "SEATED" ? `Kursi ${z.rows}×${z.columns}` : "Berdiri"}</td>
                      <td>{z.type === "SEATED" ? `${formatRupiah(z.priceRegular)} / VIP ${formatRupiah(z.priceVip)}` : formatRupiah(z.price)}</td>
                      <td className="num">{st?.sold ?? z.soldCount}</td>
                      <td className="num">{st?.held ?? z.heldCount}</td>
                      <td className="num">{st?.capacity ?? z.capacity}</td>
                      <td className="num">{formatRupiah(st?.revenue ?? 0)}</td>
                    </tr>
                  );
                })}
              </tbody>
            </table>
          </div>
        )}
        {zones.length > 0 && (
          <div className="partner-actions export-links">
            <a className="btn btn--outline btn--sm" href={api.organizer.exportUrl(event.id, "tickets")} download>
              Unduh data pembeli (CSV)
            </a>
            <a className="btn btn--outline btn--sm" href={api.organizer.exportUrl(event.id, "sales")} download>
              Unduh laporan penjualan (CSV)
            </a>
            <span className="muted">Berisi tiket lunas saja, tanpa nomor WhatsApp pembeli. Waktu dalam WIB.</span>
          </div>
        )}
      </section>

      <div className="partner-actions">
        {!event.layoutLocked && <AddSeatedZone eventId={event.id} remaining={remaining} onDone={reload} />}
        <AddStandingZone eventId={event.id} remaining={remaining} onDone={reload} />
        {editable && zones.length > 0 && (
          <button type="button" className="btn btn--primary" onClick={() => setConfirmSubmit(true)}>Ajukan untuk ditinjau admin</button>
        )}
      </div>

      {seated.length > 0 && <BlockSeats zones={seated} />}

      <BannerUploader eventId={event.id} imageUrl={event.imageUrl} onChange={reload} />
      <VenueMapUploader eventId={event.id} imageUrl={event.venueMapUrl} onChange={reload} />

      <ConfirmModal
        open={confirmSubmit}
        onClose={() => setConfirmSubmit(false)}
        title="Ajukan event ke admin?"
        description="Setelah diajukan, event tidak bisa diubah sampai admin menyetujui atau mengembalikannya ke Draft."
        confirmLabel="Ajukan event"
        busyLabel="Mengajukan…"
        onConfirm={async () => {
          await api.organizer.submit(event.id);
          setMsg("Event diajukan ke admin untuk ditinjau.");
          reload();
        }}
      />
    </div>
  );
}
