# System Design ZTix

Dokumen di folder ini menjelaskan keputusan rancangan yang kritis untuk ZTix. Semua ID (FR, NFR, AS, UC, ACT, SEQ, T) mengacu ke laporan UTS RPL "Sistem Pemesanan Tiket Event", yang dulu memakai nama TiketZona dan sekarang berganti nama menjadi ZTix.

| File | Isi |
| --- | --- |
| [01-arsitektur.md](01-arsitektur.md) | Bentuk monolith, pembagian paket, alur request, dan pemetaan ke design class diagram |
| [02-model-data.md](02-model-data.md) | Tabel, constraint, mesin status order dan kursi, format layout grid |
| [03-hold-dan-konkurensi.md](03-hold-dan-konkurensi.md) | Cara hold kursi dan kuota dibuat aman dari rebutan, termasuk hasil uji 200 permintaan bersamaan |
| [04-pembayaran.md](04-pembayaran.md) | Integrasi payment gateway, verifikasi webhook, pembayaran telat, dan reversal |
| [05-standar-keamanan.md](05-standar-keamanan.md) | Standar keamanan wajib, mana yang sudah ada di boilerplate dan mana yang wajib sebelum produksi |
| [06-operasional.md](06-operasional.md) | Konfigurasi, logging, health check, backup, dan jalur scaling |
| [07-deploy-terpisah.md](07-deploy-terpisah.md) | Rancangan deploy frontend dan backend terpisah: proxy `/api` atau CORS antar-subdomain, cookie, redirect, dan IP klien |
| [08-cache-redis.md](08-cache-redis.md) | Cache baca dan rate limit bersama di Redis: data yang di-cache, invalidasi, fail-open, dan keamanan Redis |

Dokumen terkait di luar folder ini:

- [../PRD.md](../PRD.md) untuk kebutuhan produk dan keputusan desain antarmuka.
- [../PROJECT_CONTEXT.md](../PROJECT_CONTEXT.md) untuk konteks proyek secara keseluruhan.
- [../api/](../api/) untuk API contract.
- [../database/](../database/) untuk diagram skema database.
- [../traceability.md](../traceability.md) untuk jejak kebutuhan ke kode dan test.

## Perubahan dari rancangan UTS

Implementasi mengikuti rancangan UTS. Beberapa temuan pada Soal 6 (8.3) langsung diperbaiki di boilerplate ini, sehingga ada sedikit perbedaan dengan design class diagram.

| Temuan | Perbaikan di kode |
| --- | --- |
| T1 Pembayaran telat belum dimodelkan | `order.Service.MarkPaid` menahan ulang kursi bila masih kosong, dan menandai order `NEEDS_REFUND` bila kursi sudah dibeli orang lain |
| T2 Jalur zona berdiri belum punya sequence | `inventory.QuotaInventory` diimplementasikan dan diuji (`TestCreateOrder_StandingQuota`) |
| T3 OrderService dan PaymentService saling memanggil | `payment` mendefinisikan interface `OrderSettler`, dan `order` mendefinisikan `PaymentStarter`. Kedua paket tidak saling meng-import, dan keduanya dirangkai di `internal/app` |
| T4 Status hold tersimpan di dua tempat | Lazy expiry: kursi `HELD` yang `held_until`-nya lewat dianggap tersedia saat hold baru dan saat peta kursi ditampilkan |
| T5 Tipe data antarkomponen belum digambar | `domain.PaymentInstruction`, `domain.Selection`, `domain.HoldResult`, dan `domain.SeatUnavailableError` didefinisikan eksplisit |
