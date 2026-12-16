import type { StageArea } from "../api/types";

/** Batas persegi panggung per zona, sama dengan domain.MaxStageAreas di backend. */
export const MAX_STAGE_AREAS = 10;

/**
 * Menggabungkan sel S menjadi persegi, dengan cara yang sama seperti
 * event.StageAreas di backend: deretan S menyambung ke persegi di baris
 * atasnya bila kolom awal dan lebarnya sama.
 */
export function stageAreas(cells: string[]): StageArea[] {
  const areas: StageArea[] = [];
  let open = new Map<string, number>();
  cells.forEach((line, r) => {
    const next = new Map<string, number>();
    for (let c = 0; c < line.length; ) {
      if (line[c] !== "S") {
        c++;
        continue;
      }
      const start = c;
      while (c < line.length && line[c] === "S") c++;
      const key = `${start}:${c - start}`;
      const i = open.get(key);
      const prev = i === undefined ? undefined : areas[i];
      if (i !== undefined && prev) {
        prev.rows++;
        next.set(key, i);
      } else {
        areas.push({ row: r, col: start, rows: 1, cols: c - start });
        next.set(key, areas.length - 1);
      }
    }
    open = next;
  });
  return areas;
}
