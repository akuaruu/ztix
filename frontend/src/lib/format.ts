import type { PaymentMethod } from "../api/types";

const rupiah = new Intl.NumberFormat("id-ID", { style: "currency", currency: "IDR", maximumFractionDigits: 0 });

export const formatRupiah = (n: number) => rupiah.format(n);

export const formatDateTime = (iso: string) =>
  new Intl.DateTimeFormat("id-ID", { dateStyle: "medium", timeStyle: "short" }).format(new Date(iso));

export const methodLabel: Record<PaymentMethod, string> = {
  QRIS: "QRIS",
  BCA_VA: "BCA Virtual Account",
  BNI_VA: "BNI Virtual Account",
  BRI_VA: "BRI Virtual Account",
  MANDIRI_VA: "Mandiri Virtual Account",
  SHOPEEPAY: "ShopeePay",
};

export const orderStatusLabel: Record<string, string> = {
  AWAITING_PAYMENT: "Menunggu Pembayaran",
  PAID: "Lunas",
  EXPIRED: "Kedaluwarsa",
  FAILED: "Gagal",
  CANCELLED: "Dibatalkan",
  NEEDS_REFUND: "Perlu Refund",
  REFUNDED: "Sudah Direfund",
};

export const eventStatusLabel: Record<string, string> = {
  DRAFT: "Draft",
  PENDING_REVIEW: "Menunggu Review",
  PUBLISHED: "Tayang",
  FINISHED: "Selesai",
};

/** Halaman awal setelah login, sesuai role. */
export const homeFor = (role: string) =>
  ({ ORGANIZER: "/organizer", ADMIN: "/admin", CHECKIN_STAFF: "/checkin" })[role] ?? "/";
