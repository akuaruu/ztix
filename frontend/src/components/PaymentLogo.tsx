import type { PaymentMethod } from "../api/types";
import { methodLabel } from "../lib/format";
import bca from "../assets/payment/bca.svg";
import bni from "../assets/payment/bni.svg";
import bri from "../assets/payment/bri.svg";
import mandiri from "../assets/payment/mandiri.svg";
import qris from "../assets/payment/qris.svg";
import shopeepay from "../assets/payment/shopeepay.svg";

// Berkas disajikan dari origin sendiri (atau data: bila kecil), sesuai CSP img-src.
// Sumber dan lisensi setiap logo: assets/payment/SOURCES.md.
const LOGO: Record<PaymentMethod, string> = {
  QRIS: qris,
  BCA_VA: bca,
  BNI_VA: bni,
  BRI_VA: bri,
  MANDIRI_VA: mandiri,
  SHOPEEPAY: shopeepay,
};

/**
 * Logo metode bayar. Bila nama metode sudah tertulis di sebelahnya, pakai
 * decorative agar pembaca layar tidak membacanya dua kali.
 */
export function PaymentLogo({ method, decorative = false, className = "pay-logo" }: { method: PaymentMethod; decorative?: boolean; className?: string }) {
  return (
    <img
      src={LOGO[method]}
      alt={decorative ? "" : methodLabel[method]}
      className={className}
      loading="lazy"
      decoding="async"
      draggable={false}
    />
  );
}
