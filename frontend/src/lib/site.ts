/**
 * Data situs yang belum ada di backend. Isi sesuai data asli ZTix.
 * Item yang dibiarkan kosong otomatis disembunyikan dari navbar dan footer.
 */
export const SITE = {
  name: "ZTix",
  tagline: "Platform pemesanan tiket event dengan pemilihan kursi real-time dan e-ticket QR.",
  email: "",
  /** Format internasional tanpa tanda plus, contoh: 628123456789 */
  whatsapp: "",
  instagram: "",
  tiktok: "",
  guideBuyerUrl: "",
  guideOrganizerUrl: "",
};

export const waLink = (number: string, text?: string) =>
  `https://wa.me/${number}${text ? `?text=${encodeURIComponent(text)}` : ""}`;