import type { ReactNode } from "react";
import type { StagePosition } from "../api/types";

export const STAGE_LABEL: Record<StagePosition, string> = {
  TOP: "Atas",
  BOTTOM: "Bawah",
  LEFT: "Kiri",
  RIGHT: "Kanan",
  NONE: "Tidak di tepi grid",
};

const STAGE_SENTENCE: Record<StagePosition, string> = {
  TOP: "Panggung berada di sisi atas peta kursi.",
  BOTTOM: "Panggung berada di sisi bawah peta kursi.",
  LEFT: "Panggung berada di sisi kiri peta kursi.",
  RIGHT: "Panggung berada di sisi kanan peta kursi.",
  NONE: "Tidak ada panggung di tepi peta kursi.",
};

/**
 * Menggambar panggung di sisi grid sesuai pilihan penyelenggara, agar peta
 * kursi mengikuti bentuk venue. Tulisan PANGGUNG hanya visual; posisinya
 * dibacakan lewat kalimat tersembunyi untuk pembaca layar.
 */
export function StageFrame({ position = "TOP", children }: { position?: StagePosition; children: ReactNode }) {
  const side = position === "LEFT" || position === "RIGHT";
  return (
    <div className={`stage-frame stage-frame--${position.toLowerCase()}`}>
      <p className="visually-hidden">{STAGE_SENTENCE[position]}</p>
      {position !== "NONE" && (
        <div className={`seatmap__stage seatmap__stage--${position.toLowerCase()}${side ? " seatmap__stage--side" : ""}`} aria-hidden="true">
          PANGGUNG
        </div>
      )}
      <div className="stage-frame__seats">{children}</div>
    </div>
  );
}
