# 01. Arsitektur Monolith

ZTix berjalan sebagai **satu binary Go** yang menyajikan API JSON sekaligus file frontend hasil build React. Database-nya satu PostgreSQL. Bentuk ini dipilih karena aturan terpenting ZTix, yaitu satu kursi hanya boleh dimiliki satu order (NFR-01), paling mudah dijaga di dalam satu transaksi database. Memecahnya ke beberapa service justru menambah masalah konsistensi tanpa manfaat berarti untuk skala proyek ini.

## Topologi

```mermaid
flowchart LR
  B[Browser pembeli / panitia / petugas] -->|HTTPS| RP[Reverse proxy\nTLS, kompresi]
  RP -->|HTTP| APP[ztix binary\nAPI + frontend embed\nHoldExpiryJob]
  APP -->|SQL| DB[(PostgreSQL)]
  APP -->|HTTPS charge| PG[Payment Gateway\nXendit]
  PG -->|HTTPS webhook\nPOST /api/webhooks/payment| RP
```

Reverse proxy (Caddy, Nginx, atau load balancer cloud) menangani TLS. Binary ZTix sendiri tidak memegang sertifikat.

## Struktur paket

Paket di `backend/internal` dipetakan ke kelompok class pada design class diagram (Gambar 7.2).

| Kelompok di diagram | Paket | Isi |
| --- | --- | --- |
| Boundary | `httpapi` | `CheckoutUI` diwakili endpoint `/api/orders/*` dan halaman React. `PaymentWebhookController` diwakili handler `paymentWebhook`. |
| Control / Service | `order`, `inventory`, `payment`, `ticket`, `notification`, `event`, `auth`, `job`, `admin` | `OrderService`, `SeatInventory`, `QuotaInventory`, `PaymentService`, `TicketService`, `NotificationService`, `HoldExpiryJob`. Paket `admin` adalah tambahan untuk antrean kerja admin dan tidak ada di diagram |
| Interface eksternal | `payment` (`GatewayClient`, `XenditClient`) | Penyedia pembayaran bisa diganti tanpa mengubah `PaymentService` |
| Repository | `store/postgres` | Implementasi `OrderRepository`, `SeatRepository`, `ZoneRepository`, `TicketRepository`, dan lainnya di atas `database/sql` |
| Entity | `domain` | Entity, enum, aturan kecil (lazy expiry, sisa waktu hold), dan error domain |
| Perakitan | `app` | Dependency injection manual, start server, job, dan seed |

Aturan dependensi antarpaket:

- `domain` tidak meng-import paket lain di proyek.
- Paket service hanya bergantung pada `domain` dan pada **interface yang didefinisikannya sendiri** (port). Contohnya `order.Repository`, `order.PaymentStarter`, dan `payment.OrderSettler`.
- `store/postgres` mengimplementasikan interface tersebut dan tidak dikenal oleh paket service.
- Hanya `cmd/ztix` yang meng-import driver database (`pgx/v5/stdlib`). Semua paket lain cukup memakai standard library, sehingga bisa dikompilasi dan diuji tanpa dependency eksternal.

## Alur request pembelian (UC-07)

```mermaid
sequenceDiagram
  participant P as Pembeli
  participant H as httpapi
  participant O as order.Service
  participant I as inventory (Seat/Quota)
  participant DB as PostgreSQL
  participant PS as payment.Service
  participant G as Gateway
  P->>H: POST /api/orders
  H->>O: CreateOrder
  O->>DB: BEGIN
  O->>I: Hold(order)
  I->>DB: SELECT ... FOR UPDATE + UPDATE bersyarat
  O->>DB: INSERT orders, order_items
  O->>DB: COMMIT
  P->>H: POST /api/orders/{id}/checkout
  H->>O: Checkout
  O->>PS: CreatePayment
  PS->>G: charge (expiry = sisa hold)
  G-->>P: kode bayar
  G->>H: POST /api/webhooks/payment
  H->>PS: HandleNotification (cek signature + nominal)
  PS->>O: MarkPaid
  O->>DB: BEGIN, Confirm, PAID, terbitkan tiket, COMMIT
```

Panggilan ke payment gateway sengaja dilakukan **di luar** transaksi database. Kalau gateway lambat, koneksi dan kunci baris di database tidak ikut tertahan.

## Middleware HTTP

Urutan dari luar ke dalam: `requestLog` (request ID, recover dari panic) → `securityHeaders` → `loadSession` → `csrf` (dilewati khusus untuk webhook) → router. Rate limit dan pengecekan role dipasang per endpoint.

## Kapan monolith ini perlu dipecah

Pemecahan baru layak dipertimbangkan bila salah satu kondisi berikut sudah terjadi.

1. Satu instance tidak lagi cukup menahan beban war tiket walaupun database masih longgar. Langkah pertama tetap menjalankan beberapa instance monolith yang sama (lihat 06-operasional.md), belum memecah service.
2. Notifikasi email/WhatsApp mulai memperlambat transaksi. Pindahkan pengiriman ke antrean (tabel outbox atau message broker), sedangkan logika order tetap di monolith.
3. Tim bertambah besar sehingga satu repo sering bentrok. Ini masalah organisasi, dan solusinya bisa berupa batas paket yang lebih tegas sebelum memecah deployment.
