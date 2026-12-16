# 06. Operasional

## Konfigurasi

Semua konfigurasi dibaca dari variabel lingkungan saat start (`internal/config`). Nilai yang tidak valid membuat aplikasi berhenti dengan pesan yang jelas, sehingga kesalahan konfigurasi ketahuan sebelum melayani pengguna.

| Variabel | Bawaan | Keterangan |
| --- | --- | --- |
| `APP_ENV` | `development` | `production` mengaktifkan aturan ketat di bawah |
| `HTTP_ADDR` | `:8080` | Alamat listen |
| `DATABASE_URL` | (wajib) | Contoh `postgres://ztix:...@db:5432/ztix?sslmode=disable` |
| `PUBLIC_BASE_URL` | `http://localhost:8080` | URL publik, dipakai untuk tautan di notifikasi |
| `COOKIE_SECURE` | `true` di production | Wajib `true` di production |
| `SESSION_TTL` | `12h` | Masa berlaku session |
| `HOLD_SWEEP_INTERVAL` | `30s` | Interval HoldExpiryJob, maksimal `60s` (NFR-03) |
| `SERVICE_FEE_FLAT` | `5000` | Biaya layanan per tiket dalam rupiah |
| `XENDIT_SECRET_KEY` | (wajib) | `xnd_development_...` di luar production, `xnd_production_...` di production. Nama lama `XENDIT_SERVER_KEY` masih dibaca |
| `XENDIT_WEBHOOK_TOKEN` | (wajib) | Token verifikasi webhook dari Dashboard Xendit, minimal 32 karakter |
| `TRUSTED_PROXY_HEADER` | | Isi `X-Forwarded-For` hanya bila ada tepat satu reverse proxy tepercaya |
| `SMTP_HOST` | | Server SMTP untuk email e-ticket (FR-13). Kosong berarti email hanya dicatat ke log |
| `SMTP_PORT` | `587` | `465` memakai TLS langsung, port lain wajib STARTTLS. Tanpa TLS hanya boleh ke `localhost` di luar production |
| `SMTP_USERNAME`, `SMTP_PASSWORD` | | Diisi berpasangan. Password diperlakukan sama dengan secret lain |
| `SMTP_FROM` | (wajib bila `SMTP_HOST` diisi) | Alamat pengirim, misalnya `ZTix <tiket@domainmu.id>` |
| `REDIS_URL` | | Redis untuk cache baca dan rate limit bersama (08-cache-redis.md). Production wajib `rediss://` kecuali di localhost. Kosong berarti tanpa cache |
| `REDIS_KEY_PREFIX` | `ztix:` | Awalan kunci bila satu Redis dipakai bersama aplikasi lain |
| `WHATSAPP_PHONE_NUMBER_ID`, `WHATSAPP_ACCESS_TOKEN` | | WhatsApp Cloud API untuk e-ticket (FR-13), diisi berpasangan. Kosong berarti pesan WhatsApp hanya dicatat ke log. Token diperlakukan sama dengan secret lain |
| `WHATSAPP_TEMPLATE` | `ztix_eticket` | Nama template pesan yang sudah disetujui Meta, lihat bagian Template WhatsApp |
| `WHATSAPP_TEMPLATE_LANG` | `id` | Kode bahasa template |
| `WHATSAPP_API_BASE` | `https://graph.facebook.com/v22.0` | Alamat Graph API. Ganti versinya bila Meta menghentikan versi lama. Wajib HTTPS di production |
| `EVENT_FINISH_AFTER` | `24h` | Event tayang menjadi Selesai setelah `start_at` ditambah durasi ini, antara `1h` dan `720h` |

### Template WhatsApp

Meta hanya mengizinkan pesan bebas di dalam jendela 24 jam setelah pengguna mengirim pesan ke nomor bisnis. Pembeli belum pernah mengirim pesan, sehingga e-ticket dikirim sebagai pesan template yang harus disetujui lebih dulu di WhatsApp Manager. Buat template berkategori Utility, bahasa Indonesia, dengan nama yang sama dengan `WHATSAPP_TEMPLATE`. Isinya memuat empat parameter berurutan, misalnya:

```
Halo {{1}}, pembayaran order {{2}} sudah kami terima.
Tiket kamu: {{3}}.
QR tiket ada di halaman Tiket Saya: {{4}}
Tunjukkan QR itu ke petugas di pintu masuk dan jangan bagikan ke siapa pun.
```

Seperti email, pesan ini tidak memuat QR, sehingga pesan yang diteruskan tidak bisa dipakai masuk venue. Nomor pembeli diubah ke format internasional sebelum dikirim (`0812...` menjadi `62812...`). Galat dari Cloud API dicatat hanya dengan status HTTP dan kode galat Meta, tanpa nomor tujuan, isi pesan, atau token. Selama nomor bisnis masih mode uji, Meta hanya mengirim ke nomor yang didaftarkan di daftar penerima uji, dan percobaan ke nomor lain ditolak dengan kode 131030.

## Perintah binary

```
ztix serve     # migrasi otomatis, lalu jalankan HTTP server dan job
ztix migrate   # hanya migrasi
ztix seed      # data contoh (ditolak di production)
```

Migrasi memakai `pg_advisory_xact_lock`, sehingga beberapa instance yang start bersamaan tetap menjalankan setiap file migrasi tepat sekali. Perilaku ini sudah diuji dengan lima proses migrasi paralel pada database kosong.

## Health check

| Endpoint | Arti | Dipakai untuk |
| --- | --- | --- |
| `GET /healthz` | Proses hidup | Liveness probe. Jangan restart karena database lambat. |
| `GET /readyz` | Proses hidup dan database bisa di-ping dalam 2 detik | Readiness probe dan load balancer |

## Proses latar

| Proses | Interval | Catatan |
| --- | --- | --- |
| HoldExpiryJob | 30 detik | Mengubah order lewat waktu menjadi `EXPIRED` dan melepas kursi atau kuota, 200 order per putaran |
| EventFinishJob | Saat start, lalu tiap 10 menit | Mengubah event `PUBLISHED` yang `start_at`-nya lewat lebih dari `EVENT_FINISH_AFTER` menjadi `FINISHED`, 100 event per putaran, dan mencatat `event.finish` di audit log |
| Pembersihan session | 1 jam | Menghapus session kedaluwarsa |
| Statistik cache | 5 menit | Mencatat jumlah hit, miss, dan galat Redis bila `REDIS_URL` diisi |

Semua proses aman dijalankan di beberapa instance sekaligus. EventFinishJob memakai satu UPDATE bersyarat dengan `FOR UPDATE SKIP LOCKED`, sehingga satu event hanya diubah dan dicatat sekali. `MarkFailed` mengunci baris order dan memeriksa status lama, sehingga order yang sama tidak diproses dua kali. Efeknya hanya kerja ganda yang tidak berbahaya. Bila jumlah instance sudah banyak, ubah `FindExpired` agar memakai `FOR UPDATE SKIP LOCKED`.

## Logging dan pemantauan

Log ditulis ke stdout dalam format JSON (`log/slog`). Setiap request punya `request_id` yang juga dikirim lewat header `X-Request-ID`, sehingga laporan error dari pembeli bisa dicocokkan dengan log.

Indikator yang perlu dipantau dan dibuatkan alert:

| Indikator | Ambang alert | Kaitan |
| --- | --- | --- |
| Persentase respons 5xx | > 1% selama 5 menit | NFR-05 |
| Latensi p95 `POST /api/orders` | > 2 detik | NFR-02 |
| Order `AWAITING_PAYMENT` dengan `hold_expires_at` lewat lebih dari 60 detik | > 0 | NFR-03, tanda HoldExpiryJob macet |
| Log "notifikasi dengan tanda tangan tidak valid" | Lonjakan | Kemungkinan pemalsuan webhook |
| Log "pembayaran lunas dibalik menjadi gagal" | Setiap kejadian | Perlu ditinjau admin |
| Jumlah order `NEEDS_REFUND` | Setiap kejadian | Refund manual (W-03), lalu ditandai `REFUNDED` di halaman admin |
| Log "gagal mengirim e-ticket" | Lonjakan | Kredensial SMTP atau WhatsApp bermasalah, template ditolak, atau kuota pesan habis |
| `/readyz` gagal | 3 kali berturut-turut | NFR-05 |

Kueri untuk indikator ketiga:

```sql
SELECT count(*) FROM orders
 WHERE status = 'AWAITING_PAYMENT' AND hold_expires_at < now() - interval '60 seconds';
```

Target ketersediaan 99,5% per bulan (NFR-05) berarti batas downtime sekitar 3,6 jam dalam bulan 30 hari. Pemantauan uptime dari luar (misalnya UptimeRobot atau Better Stack) cukup memanggil `/readyz` tiap menit.

## Database

- PostgreSQL 16 direkomendasikan. Versi minimal 13 karena skema memakai `gen_random_uuid()` bawaan.
- Pool koneksi aplikasi 25 koneksi per instance (`cmd/ztix/main.go`). Jumlah instance × 25 harus lebih kecil dari `max_connections` dikurangi cadangan untuk admin dan migrasi.
- Jam server aplikasi dan database harus disinkronkan dengan NTP, karena `held_until` diisi dari jam aplikasi dan dibandingkan dengan `now()` milik database.

### Backup

- [ ] Backup harian dengan `pg_dump -Fc`, disimpan terenkripsi di lokasi terpisah dari server database.
- [ ] Untuk produksi dengan transaksi nyata, aktifkan WAL archiving atau layanan database terkelola yang mendukung point-in-time recovery, sehingga data pembayaran tidak hilang lebih dari beberapa menit.
- [ ] Uji restore minimal sebulan sekali ke database terpisah. Backup yang belum pernah di-restore belum bisa dianggap ada.

## Jalur scaling

Urutan langkah bila beban bertambah, dari yang paling murah:

1. Naikkan ukuran server database dan aplikasi. Untuk skala event kampus sampai kota, satu instance biasanya cukup.
2. Jalankan beberapa instance aplikasi di belakang load balancer. Session sudah disimpan di database, sehingga tidak perlu sticky session. Isi `REDIS_URL` agar rate limiter berlaku global.
3. Sajikan file frontend lewat CDN. Header CSP tetap dipasang oleh aplikasi untuk halaman HTML.
4. Tambahkan antrean virtual (W-05) untuk event yang diperkirakan diserbu ribuan pembeli dalam detik pertama. Antrean ini membatasi berapa pembeli yang boleh masuk ke halaman pilih kursi pada saat yang sama, sehingga beban hold tetap terkendali.

Peta kursi, detail event, daftar event, dan session sudah bisa di-cache di Redis bila `REDIS_URL` diisi (08-cache-redis.md). Keputusan akhir tetap diambil oleh UPDATE bersyarat saat hold (lihat 03-hold-dan-konkurensi.md), dan rate limiter memakai Redis yang sama sehingga batasnya berlaku global.

## Uji beban untuk NFR-02

NFR-02 meminta p95 permintaan hold paling lama 2 detik dengan 500 pengguna bersamaan. Uji ini belum dijalankan. Langkah lengkap beserta target lulusnya ada di `Referensi/verifikasi-manual.md`. Ringkasnya:

1. Siapkan lingkungan staging dengan ukuran server yang sama dengan rencana produksi.
2. Buat 500 akun pembeli beserta session-nya dengan `Referensi/loadtest/seed-loadtest.sql`. Session dibuat langsung di database karena limiter auth hanya mengizinkan 10 login per menit per IP. Siapkan juga event dengan zona kursi berukuran besar (misalnya 40 × 50) di samping zona kecil dari `make seed`.
3. Setiap virtual user memakai akunnya sendiri dengan jeda rata-rata 4 detik, sehingga limiter order (20 per menit per akun) tidak perlu dinaikkan dan yang terukur adalah kinerja hold itu sendiri.
4. Jalankan `Referensi/loadtest/hold-test.js` dengan k6 sampai 500 virtual user. Setiap user memesan kursi acak lalu langsung membatalkannya bila berhasil. Pada zona kecil hampir semua user merebut kursi yang sama, sedangkan pada zona besar sebagian besar hold berhasil.
5. Catat p95 `POST /api/orders`, jumlah 409 (kursi direbut), jumlah 5xx, dan pastikan tidak ada kursi yang dimiliki dua order:

```sql
SELECT seat_id, count(*) FROM order_items oi JOIN orders o ON o.id = oi.order_id
 WHERE seat_id IS NOT NULL
   AND (o.status = 'PAID' OR (o.status = 'AWAITING_PAYMENT' AND o.hold_expires_at > now()))
 GROUP BY seat_id HAVING count(*) > 1;
```

Kueri terakhir harus mengembalikan nol baris.
