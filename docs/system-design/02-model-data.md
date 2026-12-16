# 02. Model Data dan Mesin Status

Skema lengkap ada di `backend/internal/store/postgres/migrations/0001_init.sql`, dan diagramnya (DBML untuk dbdiagram.io serta Mermaid) ada di [`../database/`](../database/). Tabelnya diturunkan dari domain class diagram (Gambar 7.1), dan multiplicity di diagram menjadi foreign key serta constraint.

## Tabel utama

| Tabel | Entity | Catatan penting |
| --- | --- | --- |
| `users` | User, Buyer, Organizer, Admin, CheckInStaff | Generalization disimpan dalam satu tabel dengan kolom `role`. Email unik tanpa membedakan huruf besar. |
| `sessions` | (desain) | Hanya menyimpan hash SHA-256 token session. |
| `events` | Event | `hold_minutes` dibatasi 10–30 (AS-04), `max_tickets_per_order` 1–10, `layout_locked` untuk AS-08. |
| `zones` | Zone, SeatedZone, StandingZone | Satu tabel dengan kolom `type`. Constraint `held_count + sold_count <= capacity` menjaga kuota. |
| `seats` | Seat | Unik per `(zone_id, row_label, number)` dan per posisi grid. Kursi `HELD` wajib punya `held_by_order` dan `held_until`. |
| `layout_templates` | LayoutTemplate | Milik penyelenggara. Saat dipakai, isinya disalin ke zona (AS-03). |
| `orders` | Order | `hold_expires_at` diindeks parsial untuk order yang masih menunggu pembayaran. |
| `order_items` | OrderItem | `seat_id` boleh kosong untuk zona berdiri (multiplicity 0..1). |
| `payments` | Payment | Satu order bisa punya beberapa percobaan bayar (1 ke 0..*). |
| `payment_notifications` | (audit) | Notifikasi mentah dari gateway, termasuk yang signature-nya tidak valid. |
| `tickets` | Ticket | `order_item_id` unik (1 item → 0..1 tiket), `qr_token` unik. |
| `check_ins` | CheckIn | `ticket_id` unik sehingga satu tiket hanya tercatat sekali (FR-14). |
| `event_staff` | (desain) | Petugas yang ditugaskan ke event tertentu, beserta waktu dan penugasnya (`assigned_at`, `assigned_by`). |
| `checkin_logs` | (desain) | Setiap pindaian QR, termasuk yang ditolak, untuk monitoring Event Partner (US-08). Ditulis dalam transaksi yang sama dengan update tiket. Token QR tidak disimpan, dan `ticket_id` kosong untuk tiket event lain atau QR yang tidak dikenal. |
| `audit_logs` | (desain) | Jejak aksi sensitif seperti approve event, verifikasi penyelenggara, pembuatan dan pencabutan akun petugas, ekspor data, penandaan refund selesai (`order.refunded`), dan event yang otomatis Selesai (`event.finish`). |

## Mesin status order

```mermaid
stateDiagram-v2
  [*] --> AWAITING_PAYMENT: hold berhasil (CreateOrder)
  AWAITING_PAYMENT --> PAID: settlement (MarkPaid)
  AWAITING_PAYMENT --> EXPIRED: hold habis / expire
  AWAITING_PAYMENT --> FAILED: deny / cancel / failure
  AWAITING_PAYMENT --> CANCELLED: dibatalkan pembeli (A3)
  EXPIRED --> PAID: pembayaran telat, kursi masih kosong (E6)
  EXPIRED --> NEEDS_REFUND: pembayaran telat, kursi sudah terjual (E6)
  FAILED --> PAID: pembayaran telat, kursi masih kosong
  FAILED --> NEEDS_REFUND: pembayaran telat, kursi sudah terjual
  AWAITING_PAYMENT --> NEEDS_REFUND: lunas tapi kursi sudah diambil order lain
  PAID --> [*]
  NEEDS_REFUND --> REFUNDED: admin mencatat refund dari dashboard Xendit (MarkRefunded)
  REFUNDED --> [*]
```

`REFUNDED` adalah status akhir. Notifikasi lunas yang terlambat atau dikirim ulang untuk order `REFUNDED` diabaikan oleh `MarkPaid`, sehingga kursi tidak ditahan ulang untuk order yang dananya sudah dikembalikan.

## Mesin status event

| Dari | Ke | Pemicu |
| --- | --- | --- |
| DRAFT | PENDING_REVIEW | Penyelenggara mengajukan event |
| PENDING_REVIEW | PUBLISHED | Admin menyetujui |
| PENDING_REVIEW | DRAFT | Admin mengembalikan ke draft |
| PUBLISHED | FINISHED | EventFinishJob, setelah `start_at` ditambah `EVENT_FINISH_AFTER` lewat |

Event `FINISHED` tidak tampil di katalog, tidak bisa dibeli, dan tidak muncul di daftar event petugas check-in. Tiket yang sudah terbit tetap tampil di halaman Tiket Saya.

Setiap perpindahan status terjadi di dalam transaksi dan diawali `SELECT ... FOR UPDATE` pada baris order, sehingga dua notifikasi yang datang bersamaan tidak bisa memproses order yang sama dua kali.

## Mesin status kursi

| Dari | Ke | Pemicu |
| --- | --- | --- |
| AVAILABLE | HELD | `HoldIfAvailable` |
| HELD (masih berlaku) | SOLD | `ConfirmHeld` saat order lunas |
| HELD | AVAILABLE | `ReleaseHeld` (order kedaluwarsa, gagal, atau dibatalkan) |
| HELD (sudah lewat) | HELD milik order lain | Lazy expiry di `HoldIfAvailable` |
| AVAILABLE | BLOCKED | Penyelenggara memblokir kursi (boleh walau layout terkunci) |
| BLOCKED | AVAILABLE | Penyelenggara membuka blokir |

Kursi `SOLD` tidak pernah kembali ke `AVAILABLE` lewat kode aplikasi. Pembatalan tiket yang sudah lunas termasuk proses refund manual (W-03).

## Format layout grid (FR-04, AS-02)

Penyelenggara mengirim layout sebagai daftar string, satu string untuk satu baris dan satu karakter untuk satu kolom.

| Karakter | Arti |
| --- | --- |
| `R` | Kursi Reguler |
| `V` | Kursi VIP |
| `.` | Lorong, tidak menjadi kursi |
| `X` | Kursi yang dibuat dalam status BLOCKED |
| `S` | Panggung di dalam grid (panggung tengah, catwalk, panggung kedua), tidak menjadi kursi |

```json
{
  "name": "Tribun A",
  "priceRegular": 150000,
  "priceVip": 350000,
  "layout": {
    "cells": ["VVVVV.VVVVV", "RRRRR.RRRRR"],
    "rowLabels": ["A", "B"]
  },
  "saveAsTemplate": "Auditorium Kampus"
}
```

Nomor kursi dihitung per baris dari kiri, dan lorong tidak diberi nomor. Pada contoh di atas, kursi pertama setelah lorong di baris A bernomor A6. Label baris bawaan adalah A, B, …, Z, lalu AA, AB, dan seterusnya. Grid dibatasi maksimal 100 × 100.

Panggung bisa digambar dengan dua cara yang boleh dipakai bersamaan. `stagePosition` menaruh panggung di salah satu tepi grid (atas, bawah, kiri, kanan, atau tidak ada), sedangkan sel `S` menaruh panggung di dalam grid. Sel S diperlakukan seperti lorong saat penomoran, lalu backend menggabungkan sel S yang bersambung menjadi persegi dan menyimpannya di `zones.stage_areas`. Penggabungan dilakukan baris demi baris: deretan S menyambung ke persegi di baris atasnya bila kolom awal dan lebarnya sama, sehingga catwalk berbentuk T menjadi dua persegi. Satu zona paling banyak punya 10 persegi panggung.

```json
"cells": ["RRR.SSS.RRR", "RRR..S..RRR", "RRR..S..RRR"]
```

Pada contoh di atas, baris A berisi kursi A1–A3 dan A4–A6, karena tiga sel S tidak diberi nomor. Panggungnya tersimpan sebagai `[{"row":0,"col":4,"rows":1,"cols":3}, {"row":1,"col":5,"rows":2,"cols":1}]`.

## Kapasitas izin venue

Setiap event baru wajib membawa `venueCapacity`, yaitu jumlah orang yang diizinkan di venue. Total kursi semua zona kursi, termasuk kursi diblokir karena bisa dibuka lagi, ditambah kuota semua zona berdiri tidak boleh melebihinya. Pemeriksaan dilakukan di dalam transaksi yang sama dengan penyimpanan zona, setelah baris event dikunci `FOR UPDATE`, sehingga dua zona yang ditambahkan bersamaan tidak sama-sama lolos memakai sisa kapasitas yang sama. Event yang dibuat sebelum migrasi 0007 tidak punya kapasitas dan tidak diperiksa.
