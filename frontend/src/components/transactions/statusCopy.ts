import type { OrderStatus } from "../../api/types";

/** Penjelasan singkat tiap status, memakai istilah pembeli (tanpa "hold", "webhook"). */
export const statusExplanation: Record<"buyer" | "partner", Record<OrderStatus, string>> = {
  buyer: {
    AWAITING_PAYMENT: "Tiketmu sedang ditahan. Selesaikan pembayaran sebelum waktunya habis.",
    PAID: "Pembayaran diterima. E-ticket sudah terbit dan bisa dilihat di Tiketku.",
    EXPIRED: "Waktu pembayaran habis, jadi kursi atau kuota sudah dilepas. Pesan ulang bila masih tersedia.",
    FAILED: "Pembayaran tidak berhasil diproses. Tidak ada dana yang ditarik untuk pesanan ini.",
    CANCELLED: "Pesanan dibatalkan dan kursi atau kuota sudah dilepas.",
    NEEDS_REFUND: "Pembayaranmu masuk setelah waktu habis dan tiketnya sudah dibeli orang lain. Admin ZTix akan memproses pengembalian dana.",
    REFUNDED: "Dana pesanan ini sudah dikembalikan ke metode bayar yang kamu pakai. Lama masuknya bergantung pada bank atau e-wallet.",
  },
  partner: {
    AWAITING_PAYMENT: "Pembeli sedang membayar. Kursi atau kuota ditahan sampai waktu habis.",
    PAID: "Lunas. E-ticket sudah terbit untuk pembeli.",
    EXPIRED: "Pembeli tidak membayar tepat waktu. Kursi atau kuota sudah kembali tersedia.",
    FAILED: "Pembayaran gagal di payment gateway.",
    CANCELLED: "Dibatalkan oleh pembeli sebelum membayar.",
    NEEDS_REFUND: "Dibayar setelah waktu habis dan tiketnya sudah terjual ke order lain. Admin ZTix memproses refund manual.",
    REFUNDED: "Dana sudah dikembalikan ke pembeli oleh admin ZTix. Order ini tidak dihitung sebagai penjualan.",
  },
};
