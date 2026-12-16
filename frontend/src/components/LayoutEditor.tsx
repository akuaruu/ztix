import { useMemo } from "react";
import type { StagePosition } from "../api/types";
import { MAX_STAGE_AREAS, stageAreas } from "../lib/stage";
import { STAGE_LABEL, StageFrame } from "./StageFrame";

/** Jenis sel grid, sama dengan format layout di backend (docs/system-design/02-model-data.md). */
export type Cell = "R" | "V" | "." | "X" | "S";

const CELL_INFO: Record<Cell, { label: string; cls: string }> = {
  R: { label: "Reguler", cls: "cell--regular" },
  V: { label: "VIP", cls: "cell--vip" },
  ".": { label: "Lorong", cls: "cell--aisle" },
  X: { label: "Diblokir", cls: "cell--blocked" },
  S: { label: "Panggung", cls: "cell--stage" },
};

export const MAX_GRID = 100;

export function rowLabel(i: number): string {
  let label = "";
  for (let n = i; n >= 0; n = Math.floor(n / 26) - 1) label = String.fromCharCode(65 + (n % 26)) + label;
  return label;
}

/** Ubah ukuran grid tanpa membuang isi sel yang masih muat. Sel baru diisi kursi Reguler. */
export function resizeGrid(cells: string[], rows: number, cols: number): string[] {
  const out: string[] = [];
  for (let r = 0; r < rows; r++) {
    const line = cells[r] ?? "";
    out.push(line.slice(0, cols).padEnd(cols, "R"));
  }
  return out;
}

interface Props {
  cells: string[];
  brush: Cell;
  disabled?: boolean;
  stage: StagePosition;
  onBrush: (c: Cell) => void;
  onStage: (p: StagePosition) => void;
  onChange: (cells: string[]) => void;
}

const STAGE_OPTIONS: StagePosition[] = ["TOP", "BOTTOM", "LEFT", "RIGHT", "NONE"];

/**
 * Editor layout zona kursi (FR-04). Penyelenggara memilih "kuas" lalu mengklik sel.
 * Kerangka ini sengaja sederhana: belum ada drag untuk mengisi banyak sel sekaligus.
 */
export function LayoutEditor({ cells, brush, disabled, stage, onBrush, onStage, onChange }: Props) {
  const rows = cells.length;
  const cols = cells[0]?.length ?? 0;

  const count = useMemo(() => {
    const c = { R: 0, V: 0, ".": 0, X: 0, S: 0 };
    for (const line of cells) for (const ch of line) c[ch as Cell]++;
    return c;
  }, [cells]);
  const stageParts = useMemo(() => stageAreas(cells).length, [cells]);

  const paint = (r: number, c: number) => {
    const line = cells[r] ?? "";
    if (line[c] === brush) return;
    const next = [...cells];
    next[r] = line.slice(0, c) + brush + line.slice(c + 1);
    onChange(next);
  };

  return (
    <div className="layout-editor">
      <fieldset className="brush" disabled={disabled}>
        <legend>Kuas</legend>
        {(Object.keys(CELL_INFO) as Cell[]).map((k) => (
          <label key={k} className="brush__item">
            <input type="radio" name="brush" value={k} checked={brush === k} onChange={() => onBrush(k)} />
            <span className={`cell cell--legend ${CELL_INFO[k].cls}`} aria-hidden="true" />
            {CELL_INFO[k].label}
          </label>
        ))}
      </fieldset>

      <fieldset className="brush" disabled={disabled} aria-describedby="stage-hint">
        <legend>Panggung di tepi grid</legend>
        {STAGE_OPTIONS.map((p) => (
          <label key={p} className="brush__item">
            <input type="radio" name="stage" value={p} checked={stage === p} onChange={() => onStage(p)} />
            {STAGE_LABEL[p]}
          </label>
        ))}
      </fieldset>
      <p id="stage-hint" className="muted">
        Panggung tengah, catwalk, atau panggung kedua digambar langsung di grid dengan kuas Panggung. Sel panggung tidak menjadi kursi.
      </p>

      <StageFrame position={stage}>
        <div className="seatmap__scroll">
          <div
            className="layout-editor__grid"
            role="grid"
            aria-label={`Layout ${rows} baris kali ${cols} kolom`}
          >
            {cells.map((line, r) => (
              <div key={r} role="row" className="layout-editor__row">
                <span role="rowheader" className="seatmap__rowlabel">{rowLabel(r)}</span>
                {[...line].map((ch, c) => {
                  const info = CELL_INFO[ch as Cell];
                  return (
                    <button
                      key={c}
                      type="button"
                      role="gridcell"
                      disabled={disabled}
                      className={`cell ${info.cls}`}
                      aria-label={`Baris ${rowLabel(r)} kolom ${c + 1}: ${info.label}`}
                      onClick={() => paint(r, c)}
                    />
                  );
                })}
              </div>
            ))}
          </div>
        </div>
      </StageFrame>
      <p className="muted" aria-live="polite">
        {count.R + count.V + count.X} kursi: {count.R} Reguler, {count.V} VIP, {count.X} diblokir. {count["."]} sel lorong
        {count.S > 0 ? `, ${count.S} sel panggung.` : "."}
      </p>
      {stageParts > MAX_STAGE_AREAS && (
        <p className="alert" role="alert">
          Panggung di grid terpecah menjadi {stageParts} bagian, padahal maksimal {MAX_STAGE_AREAS}. Satukan sel panggung yang berdekatan menjadi bentuk persegi.
        </p>
      )}
    </div>
  );
}
