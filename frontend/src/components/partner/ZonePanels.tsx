import { useCallback, useEffect, useState, type FormEvent } from "react";
import { api } from "../../api/client";
import type { OrganizerZone, Seat, StagePosition, TemplateSummary } from "../../api/types";
import { errorText } from "../../lib/errors";
import { LayoutEditor, MAX_GRID, resizeGrid, rowLabel, type Cell } from "../LayoutEditor";
import { STAGE_LABEL } from "../StageFrame";

// Panel pengelolaan zona di halaman Ringkasan event (FR-03, FR-04, FR-05, AS-08).
// Form ditampilkan inline, bukan modal, karena editor layout butuh ruang lebar.

interface ZoneFormProps {
  eventId: string;
  /** Sisa kapasitas izin venue; null bila event lama belum punya kapasitas. */
  remaining: number | null;
  onDone: () => void;
}

function RemainingHint({ remaining }: { remaining: number | null }) {
  if (remaining === null) return null;
  return <p className="muted">Sisa kapasitas izin venue: {remaining.toLocaleString("id-ID")} orang. Kursi yang diblokir ikut dihitung.</p>;
}

const overCapacity = (need: number, remaining: number | null) =>
  remaining !== null && need > remaining
    ? `Zona ini berisi ${need.toLocaleString("id-ID")} orang, sedangkan sisa kapasitas izin venue ${remaining.toLocaleString("id-ID")} orang. Kurangi kursi atau kuota zona.`
    : "";

export function AddSeatedZone({ eventId, remaining, onDone }: ZoneFormProps) {
  const [open, setOpen] = useState(false);
  const [name, setName] = useState("");
  const [priceRegular, setPriceRegular] = useState(0);
  const [priceVip, setPriceVip] = useState(0);
  const [size, setSize] = useState({ rows: 5, cols: 10 });
  const [cells, setCells] = useState<string[]>(() => resizeGrid([], 5, 10));
  const [brush, setBrush] = useState<Cell>("R");
  const [stage, setStage] = useState<StagePosition>("TOP");
  const [templates, setTemplates] = useState<TemplateSummary[]>([]);
  const [templateId, setTemplateId] = useState("");
  const [saveAs, setSaveAs] = useState("");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");

  useEffect(() => {
    if (open) api.organizer.templates().then(setTemplates).catch(() => setTemplates([]));
  }, [open]);

  const resize = (rows: number, cols: number) => {
    const r = Math.min(MAX_GRID, Math.max(1, rows || 1));
    const c = Math.min(MAX_GRID, Math.max(1, cols || 1));
    setSize({ rows: r, cols: c });
    setCells((cur) => resizeGrid(cur, r, c));
  };

  const submit = async (e: FormEvent) => {
    e.preventDefault();
    // Jumlah kursi template baru diketahui server, jadi hanya layout baru yang dicek di sini.
    const seatCount = templateId ? 0 : cells.join("").replace(/[^RVX]/g, "").length;
    const over = overCapacity(seatCount, remaining);
    setError(over);
    if (over) return;
    setBusy(true);
    try {
      await api.organizer.addSeatedZone(eventId, {
        name, priceRegular, priceVip, stagePosition: stage,
        ...(templateId ? { templateId } : { layout: { cells, rowLabels: cells.map((_, i) => rowLabel(i)) } }),
        ...(saveAs && !templateId ? { saveAsTemplate: saveAs } : {}),
      });
      setOpen(false);
      onDone();
    } catch (err) {
      setError(errorText(err, "Gagal menyimpan zona."));
    } finally {
      setBusy(false);
    }
  };

  if (!open) return <button type="button" className="btn btn--outline" onClick={() => setOpen(true)}>Tambah zona kursi</button>;

  return (
    <section className="panel" aria-labelledby="zk-h">
      <h2 id="zk-h" className="panel__title">Tambah zona kursi</h2>
      <RemainingHint remaining={remaining} />
      <form className="form" onSubmit={submit}>
        <label>Nama zona<input required value={name} onChange={(e) => setName(e.target.value)} placeholder="Tribun A" /></label>
        <div className="form__row">
          <label>Harga Reguler (Rp)<input required type="number" min={0} value={priceRegular} onChange={(e) => setPriceRegular(Number(e.target.value))} /></label>
          <label>Harga VIP (Rp)<input required type="number" min={0} value={priceVip} onChange={(e) => setPriceVip(Number(e.target.value))} /></label>
        </div>
        <label>
          Pakai template layout
          <select value={templateId} onChange={(e) => setTemplateId(e.target.value)}>
            <option value="">Tidak, susun layout baru</option>
            {templates.map((t) => <option key={t.id} value={t.id}>{t.name} ({t.rows}×{t.columns})</option>)}
          </select>
        </label>
        {templateId ? (
          <>
            <p className="muted">Layout template akan disalin ke zona ini. Perubahan template nanti tidak memengaruhi event ini (AS-03).</p>
            <label>
              Panggung di tepi grid
              <select value={stage} onChange={(e) => setStage(e.target.value as StagePosition)}>
                {(Object.keys(STAGE_LABEL) as StagePosition[]).map((p) => <option key={p} value={p}>{STAGE_LABEL[p]}</option>)}
              </select>
            </label>
          </>
        ) : (
          <>
            <div className="form__row">
              <label>Jumlah baris<input type="number" min={1} max={MAX_GRID} value={size.rows} onChange={(e) => resize(Number(e.target.value), size.cols)} /></label>
              <label>Jumlah kolom<input type="number" min={1} max={MAX_GRID} value={size.cols} onChange={(e) => resize(size.rows, Number(e.target.value))} /></label>
            </div>
            <LayoutEditor cells={cells} brush={brush} stage={stage} onBrush={setBrush} onStage={setStage} onChange={setCells} />
            <label>Simpan juga sebagai template (opsional)<input value={saveAs} onChange={(e) => setSaveAs(e.target.value)} placeholder="Auditorium Kampus" /></label>
          </>
        )}
        {error && <p className="alert" role="alert">{error}</p>}
        <div className="form__actions">
          <button type="button" className="btn btn--outline" onClick={() => setOpen(false)} disabled={busy}>Batal</button>
          <button className="btn btn--primary" disabled={busy}>{busy ? "Menyimpan…" : "Simpan zona"}</button>
        </div>
      </form>
    </section>
  );
}

export function AddStandingZone({ eventId, remaining, onDone }: ZoneFormProps) {
  const [open, setOpen] = useState(false);
  const [f, setF] = useState({ name: "", capacity: 100, price: 0 });
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");

  const submit = async (e: FormEvent) => {
    e.preventDefault();
    const over = overCapacity(f.capacity, remaining);
    setError(over);
    if (over) return;
    setBusy(true);
    try {
      await api.organizer.addStandingZone(eventId, f);
      setOpen(false);
      onDone();
    } catch (err) {
      setError(errorText(err, "Gagal menyimpan zona."));
    } finally {
      setBusy(false);
    }
  };

  if (!open) return <button type="button" className="btn btn--outline" onClick={() => setOpen(true)}>Tambah zona berdiri</button>;
  return (
    <section className="panel" aria-labelledby="zb-h">
      <h2 id="zb-h" className="panel__title">Tambah zona berdiri</h2>
      <RemainingHint remaining={remaining} />
      <form className="form" onSubmit={submit}>
        <label>Nama zona<input required value={f.name} onChange={(e) => setF({ ...f, name: e.target.value })} placeholder="Festival" /></label>
        <div className="form__row">
          <label>Kuota orang<input required type="number" min={1} value={f.capacity} onChange={(e) => setF({ ...f, capacity: Number(e.target.value) })} /></label>
          <label>Harga (Rp)<input required type="number" min={0} value={f.price} onChange={(e) => setF({ ...f, price: Number(e.target.value) })} /></label>
        </div>
        {error && <p className="alert" role="alert">{error}</p>}
        <div className="form__actions">
          <button type="button" className="btn btn--outline" onClick={() => setOpen(false)} disabled={busy}>Batal</button>
          <button className="btn btn--primary" disabled={busy}>{busy ? "Menyimpan…" : "Simpan zona"}</button>
        </div>
      </form>
    </section>
  );
}

const seatStatusText: Record<Seat["status"], string> = {
  AVAILABLE: "tersedia",
  HELD: "ditahan",
  SOLD: "terjual",
  BLOCKED: "diblokir",
};

export function BlockSeats({ zones }: { zones: OrganizerZone[] }) {
  const [zoneId, setZoneId] = useState(zones[0]?.id ?? "");
  const [seats, setSeats] = useState<Seat[]>([]);
  const [error, setError] = useState("");

  const load = useCallback(() => {
    if (zoneId) api.organizer.seats(zoneId).then(setSeats).catch((e) => setError(errorText(e, "Gagal memuat kursi.")));
  }, [zoneId]);
  useEffect(load, [load]);

  const toggle = async (s: Seat) => {
    setError("");
    try {
      await api.organizer.blockSeat(zoneId, s.id, s.status !== "BLOCKED");
      load();
    } catch (e) {
      setError(errorText(e, "Gagal mengubah kursi."));
    }
  };

  const rows = [...new Set(seats.map((s) => s.gridRow))].sort((a, b) => a - b);

  return (
    <section className="panel" aria-labelledby="bk-h">
      <h2 id="bk-h" className="panel__title">Blokir kursi</h2>
      <p className="muted">Kursi yang diblokir tidak dijual, misalnya untuk kamera atau tamu undangan. Kursi terjual atau sedang ditahan tidak bisa diubah.</p>
      <div className="form">
        <label>
          Zona
          <select value={zoneId} onChange={(e) => setZoneId(e.target.value)}>
            {zones.map((z) => <option key={z.id} value={z.id}>{z.name}</option>)}
          </select>
        </label>
      </div>
      {error && <p className="alert" role="alert">{error}</p>}
      <div className="seatmap__scroll">
        <div className="layout-editor__grid">
          {rows.map((r) => (
            <div key={r} className="layout-editor__row">
              <span className="seatmap__rowlabel">{seats.find((s) => s.gridRow === r)?.rowLabel}</span>
              {seats.filter((s) => s.gridRow === r).map((s) => {
                const canToggle = s.status === "AVAILABLE" || s.status === "BLOCKED";
                return (
                  <button
                    key={s.id}
                    type="button"
                    disabled={!canToggle}
                    aria-pressed={s.status === "BLOCKED"}
                    aria-label={`Kursi ${s.rowLabel}${s.number}, ${seatStatusText[s.status]}`}
                    className={`seat seat--${s.status.toLowerCase()} seat--${s.class.toLowerCase()}`}
                    onClick={() => toggle(s)}
                  >
                    {s.status === "BLOCKED" ? "" : s.number}
                  </button>
                );
              })}
            </div>
          ))}
        </div>
      </div>
    </section>
  );
}
