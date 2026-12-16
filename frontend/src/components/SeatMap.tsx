import { useMemo } from "react";
import type { Seat, SeatStatus, Zone } from "../api/types";
import { formatRupiah } from "../lib/format";
import { StageFrame } from "./StageFrame";

const statusText: Record<SeatStatus, string> = {
  AVAILABLE: "tersedia",
  HELD: "sedang ditahan pembeli lain",
  SOLD: "terjual",
  BLOCKED: "tidak dijual",
};

interface Props {
  zone: Zone;
  seats: Seat[];
  selected: string[];
  max: number;
  onToggle: (seatId: string) => void;
}

/**
 * Peta kursi grid (FR-04, FR-07). Status dibedakan dengan warna DAN pola/simbol,
 * sehingga tetap terbaca oleh pengguna buta warna. Lihat skill ztix-frontend-design.
 */
export function SeatMap({ zone, seats, selected, max, onToggle }: Props) {
  const areas = useMemo(() => zone.stageAreas ?? [], [zone.stageAreas]);
  const cols = zone.columns ?? Math.max(0, ...seats.map((s) => s.gridCol + 1));
  const rows = zone.rows ?? Math.max(0, ...seats.map((s) => s.gridRow + 1), ...areas.map((a) => a.row + a.rows));

  // Setiap sel ditempatkan eksplisit di grid CSS agar persegi panggung bisa
  // merentang beberapa baris dan kolom tanpa menggeser kursi di sekitarnya.
  const { bySpot, labels, covered } = useMemo(() => {
    const bySpot = new Map<string, Seat>();
    const labels = new Map<number, string>();
    for (const s of seats) {
      bySpot.set(`${s.gridRow}:${s.gridCol}`, s);
      if (!labels.has(s.gridRow)) labels.set(s.gridRow, s.rowLabel);
    }
    const covered = new Set<string>();
    for (const a of areas) {
      for (let r = a.row; r < a.row + a.rows; r++) for (let c = a.col; c < a.col + a.cols; c++) covered.add(`${r}:${c}`);
    }
    return { bySpot, labels, covered };
  }, [seats, areas]);

  const full = selected.length >= max;
  const cells = [];
  for (let r = 0; r < rows; r++) {
    const label = labels.get(r);
    if (label) {
      cells.push(
        <span key={`l${r}`} className="seatmap__rowlabel" aria-hidden="true" style={{ gridRow: r + 1, gridColumn: 1 }}>{label}</span>,
      );
    }
    for (let c = 0; c < cols; c++) {
      const key = `${r}:${c}`;
      if (covered.has(key)) continue;
      const place = { gridRow: r + 1, gridColumn: c + 2 };
      const s = bySpot.get(key);
      if (!s) {
        cells.push(<span key={key} className="seat seat--aisle" aria-hidden="true" style={place} />);
        continue;
      }
      const isSel = selected.includes(s.id);
      const price = s.class === "VIP" ? zone.priceVip ?? 0 : zone.priceRegular ?? 0;
      const disabled = s.status !== "AVAILABLE" || (full && !isSel);
      cells.push(
        <button
          key={key}
          type="button"
          style={place}
          className={`seat seat--${s.status.toLowerCase()} seat--${s.class.toLowerCase()}${isSel ? " seat--selected" : ""}`}
          aria-pressed={isSel}
          disabled={disabled}
          aria-label={`Kursi ${s.rowLabel}${s.number}, ${s.class === "VIP" ? "VIP" : "Reguler"}, ${statusText[s.status]}, ${formatRupiah(price)}`}
          title={`${s.rowLabel}${s.number} · ${s.class === "VIP" ? "VIP" : "Reguler"} · ${formatRupiah(price)}`}
          onClick={() => onToggle(s.id)}
        >
          {isSel ? "✓" : s.status === "SOLD" ? "×" : s.number}
        </button>,
      );
    }
  }
  areas.forEach((a, i) => {
    const text = a.cols >= 3 ? "horizontal" : a.rows >= 3 ? "vertical" : "";
    cells.push(
      <span
        key={`s${i}`}
        className={`seatmap__stage-area${text === "vertical" ? " seatmap__stage-area--vertical" : ""}`}
        aria-hidden="true"
        title="Panggung"
        style={{ gridRow: `${a.row + 1} / span ${a.rows}`, gridColumn: `${a.col + 2} / span ${a.cols}` }}
      >
        {text && "PANGGUNG"}
      </span>,
    );
  });

  return (
    <div className="seatmap">
      <StageFrame position={zone.stagePosition}>
        {areas.length > 0 && (
          <p className="visually-hidden">Sebagian panggung berada di dalam area kursi, misalnya panggung tengah atau catwalk.</p>
        )}
        <div className="seatmap__scroll">
          <div
            className="seatmap__grid"
            role="group"
            aria-label={`Peta kursi ${zone.name}`}
            style={{ gridTemplateColumns: `2.5rem repeat(${cols}, var(--seat-size))`, gridTemplateRows: `repeat(${rows}, var(--seat-size))` }}
          >
            {cells}
          </div>
        </div>
      </StageFrame>
      <Legend zone={zone} />
      <p className="seatmap__hint" aria-live="polite">
        {selected.length} dari maksimal {max} kursi dipilih{full ? ". Batas per order sudah tercapai." : "."}
      </p>
    </div>
  );
}

function Legend({ zone }: { zone: Zone }) {
  const items: [string, string][] = [
    ["seat--available seat--regular", `Reguler tersedia · ${formatRupiah(zone.priceRegular ?? 0)}`],
    ...(zone.priceVip ? ([["seat--available seat--vip", `VIP tersedia · ${formatRupiah(zone.priceVip)}`]] as [string, string][]) : []),
    ["seat--selected", "Pilihanmu"],
    ["seat--held", "Ditahan orang lain"],
    ["seat--sold", "Terjual"],
    ["seat--blocked", "Tidak dijual"],
    ...(zone.stageAreas?.length ? ([["seatmap__stage-area", "Panggung"]] as [string, string][]) : []),
  ];
  return (
    <ul className="legend" aria-label="Keterangan status kursi">
      {items.map(([cls, text]) => (
        <li key={text}>
          <span className={`seat seat--legend ${cls}`} aria-hidden="true" />
          {text}
        </li>
      ))}
    </ul>
  );
}