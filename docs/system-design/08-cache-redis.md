# 08. Cache dan Rate Limit dengan Redis

Saat war tiket, sebagian besar beban database berasal dari bacaan yang sama berulang kali: halaman depan, detail event, peta kursi, dan pencarian session untuk setiap request yang membawa cookie. Bacaan seperti ini tidak butuh data yang benar sampai milidetik, sedangkan hold kursi dan pembayaran justru wajib benar. Karena itu ZTix memakai Redis sebagai cache baca di depan PostgreSQL dan sebagai penyimpanan rate limit bersama, tetapi tidak pernah sebagai tempat mengambil keputusan.

Kodenya ada di `backend/internal/cache`. Redis bersifat opsional: tanpa `REDIS_URL` aplikasi berjalan persis seperti sebelumnya, yaitu semua baca langsung ke database dan rate limit dihitung per instance.

## Prinsip

1. **Redis bukan sumber kebenaran.** Hold kursi, kuota berdiri, status order, pembayaran, dan check-in tetap diputuskan PostgreSQL dengan kunci baris dan UPDATE bersyarat (03-hold-dan-konkurensi.md). Data di cache hanya dipakai untuk tampilan. Bila pembeli melihat peta yang sedikit basi, hasil terburuknya adalah jawaban `409 SEAT_UNAVAILABLE` dari database, lalu peta dimuat ulang. NFR-01 tidak bergantung pada cache.
2. **Fail-open.** Redis yang mati atau lambat tidak boleh menghentikan penjualan. Setiap galat Redis diperlakukan sebagai cache miss, sehingga permintaan dilayani dari database. `/readyz` sengaja tidak memeriksa Redis.
3. **Invalidasi setelah commit.** Redis adalah sistem eksternal, jadi tidak boleh dipanggil di dalam `WithinTx` (aturan 3 di CLAUDE.md). Cache dihapus setelah transaksi selesai, sehingga tidak ada kasus cache sudah dihapus tetapi transaksinya batal.
4. **Setiap kunci punya TTL.** Invalidasi bisa gagal (misalnya Redis sedang putus), jadi TTL menjadi batas atas berapa lama data basi bisa terlihat.

## Data yang di-cache

| Kunci | Isi | TTL | Dihapus saat |
| --- | --- | --- | --- |
| `event:list` | Daftar event tayang untuk halaman depan | 15 detik | Zona baru, gambar diganti atau dihapus, event disetujui admin |
| `event:{id}` | Detail event tayang beserta zonanya, termasuk sisa kuota zona berdiri | 5 detik | Semua perubahan di atas, ditambah hold, pembayaran, pembatalan, dan pelepasan di event itu |
| `seatmap:{zoneId}` | Status kursi mentah beserta `held_until` | 2 detik | Hold, pembayaran, pembatalan, pelepasan, dan blokir kursi di zona itu, serta event disetujui |
| `session:{hash token}` | Pengguna (tanpa hash password dan Google subject), token CSRF, dan masa berlaku session | 30 detik | Logout, petugas dicabut, penyelenggara diverifikasi |
| `user-sessions:{userId}` | Daftar kunci session milik satu pengguna, untuk menghapus semuanya sekaligus | 2 menit | Ikut terhapus bersama session-nya |

Semua kunci diberi awalan `REDIS_KEY_PREFIX` (bawaan `ztix:`) dan versi skema `v1:`, misalnya `ztix:v1:seatmap:<id>`. Versi dinaikkan bila bentuk nilai berubah, agar instance lama dan baru tidak saling membaca format yang berbeda saat deploy bergulir.

Peta kursi disimpan dalam bentuk mentah, bukan status efektif. Lazy expiry (temuan T4) tetap dihitung dengan jam server saat peta dibaca, sehingga kursi yang hold-nya baru habis langsung tampil tersedia walaupun nilainya berasal dari cache.

Event yang belum tayang dan ID yang tidak ada di-cache sebagai "tidak ditemukan" paling lama 5 detik. Penanda ini mencegah ID acak yang dikirim berulang selalu sampai ke database. Saat admin menyetujui event, penanda untuk event dan semua zonanya dihapus, sehingga event langsung terlihat.

## Data yang sengaja tidak di-cache

| Data | Alasan |
| --- | --- |
| Hold, order, pembayaran, webhook | Harus diputuskan dengan kunci baris di PostgreSQL (NFR-01, aturan 1, 2, dan 4) |
| Harga untuk menghitung total order | Total dihitung server dari database di jalur pembuatan order (aturan 5) |
| Check-in | Satu UPDATE atomik per tiket; cache tidak mempercepat apa pun dan berisiko meloloskan tiket ganda |
| Halaman penyelenggara dan admin | Lalu lintasnya kecil, dan penyelenggara perlu melihat angka yang persis |
| Banner dan denah | Sudah memakai `Cache-Control: public, max-age=31536000, immutable` dengan alamat berversi, sehingga di-cache browser dan CDN. Menyimpan gambar ratusan KB di Redis justru boros memori |

## Mencegah lonjakan query

- **Singleflight.** Bila 500 pembeli membuka peta kursi yang sama tepat saat kuncinya kedaluwarsa, hanya satu query yang dijalankan per instance, dan hasilnya dibagi ke semua yang menunggu. Query ini dilepas dari pembatalan request (dengan batas 10 detik), agar satu pembeli yang menutup tab tidak menggagalkan pembeli lain yang menunggu hasil yang sama.
- **Jitter TTL ±10%.** Kunci yang diisi bersamaan tidak kedaluwarsa bersamaan.
- **Lupakan load lama saat invalidasi.** Setelah cache dihapus, permintaan berikutnya memulai query baru dan tidak ikut menunggu query lama yang mungkin membaca data sebelum perubahan.

Masih ada satu celah kecil yang disengaja: query yang mulai sebelum commit dan selesai sesudah invalidasi bisa menulis data lama ke cache. Data itu hanya bertahan sepanjang TTL kuncinya (paling lama 2 detik untuk peta kursi), dan keputusan hold tetap di database.

## Session

- Kunci memakai SHA-256 token, sama dengan kolom `sessions.token_hash`, sehingga isi Redis tidak bisa dipakai sebagai cookie.
- Nilai yang disimpan tidak memuat hash password dan Google subject.
- Masa berlaku selalu dicek dari nilai `expires_at` session, bukan dari TTL cache.
- Logout menghapus session di database lalu di cache. Pencabutan petugas dan verifikasi penyelenggara menghapus semua session pengguna itu dari cache lewat daftar `user-sessions`.
- Bila invalidasi gagal atau terjadi bersamaan dengan pengisian cache, session lama bisa bertahan paling lama 30 detik. Untuk petugas yang dicabut, risiko ini tertutup karena `POST /api/checkin` dan daftar event petugas tetap memeriksa penugasan di database.

## Rate limit bersama

Tanpa Redis, setiap instance punya bucket sendiri, sehingga penyerang yang berpindah-pindah instance mendapat jatah berlipat. Dengan Redis, bucket disimpan bersama:

- Token bucket dijalankan sebagai skrip Lua sehingga atomik, dan waktunya diambil dari jam server Redis (`TIME`) agar instance dengan jam berbeda tetap konsisten.
- Kunci asli (IP atau ID pengguna) di-hash sebelum menjadi kunci Redis, sehingga alamat IP tidak tersimpan apa adanya.
- Umur kunci sama dengan waktu bucket terisi penuh lagi, sehingga limiter per jam untuk akun petugas tidak ter-reset lebih awal.
- Bila Redis galat, limiter jatuh ke bucket lokal per instance. Permintaan tetap dibatasi, hanya batasnya tidak lagi dibagi.

## Ketahanan

- Timeout pendek: dial 2 detik, baca dan tulis 500 ms, satu kali coba ulang. Cache yang lambat lebih buruk daripada tanpa cache.
- **Circuit breaker.** Setelah satu galat jaringan, Redis dilewati selama 5 detik dan semua permintaan langsung ke database tanpa menunggu timeout. Pembatalan oleh pemanggil tidak membuka breaker.
- Galat Redis dicatat paling sering sekali per 30 detik beserta jumlahnya, agar log tidak banjir saat Redis mati.
- Statistik hit, miss, dan galat dicatat tiap 5 menit (`statistik cache`) untuk menilai apakah TTL sudah tepat.

## Keamanan dan konfigurasi Redis

- `REDIS_URL` memuat password, jadi diperlakukan sama dengan `DATABASE_URL`: hanya di `backend/.env` atau secret manager, tidak pernah dicatat ke log. Pesan galat konfigurasi sengaja tidak menyertakan URL.
- Production wajib `rediss://` (TLS minimal 1.2) kecuali Redis berada di mesin yang sama. `config.Load` menolak bila syarat ini dilanggar.
- Redis wajib memakai password dan tidak boleh terbuka ke internet. `docker-compose.yml` hanya membuka port ke `127.0.0.1`.
- Isi Redis memuat data pribadi (nama dan email pengguna di cache session), jadi persistence dimatikan (`--save ""`, `--appendonly no`). Semua isinya bisa dibangun ulang dari PostgreSQL.
- Pakai `maxmemory` dengan kebijakan `allkeys-lru`, agar Redis yang penuh membuang kunci lama dan tidak menolak tulis.
- Klien memakai RESP2 dan tanpa `CLIENT SETINFO`, sehingga cocok untuk Redis 6 ke atas, Valkey, dan layanan terkelola seperti Upstash atau Redis Cloud. Penghapusan kunci dikirim satu per satu dalam pipeline agar tetap jalan di Redis Cluster.

| Variabel | Bawaan | Keterangan |
| --- | --- | --- |
| `REDIS_URL` | kosong | `redis://:password@host:6379/0`, atau `rediss://` untuk TLS. Kosong berarti tanpa cache |
| `REDIS_KEY_PREFIX` | `ztix:` | Awalan kunci bila satu Redis dipakai bersama aplikasi lain |

Untuk development, jalankan `make dev-redis` lalu isi `REDIS_URL=redis://:ztix-dev-only@localhost:6379/0`.

## Bukan untuk antrean

Redis di ZTix hanya dipakai sebagai cache dan rate limiter. Pengiriman e-ticket tidak dipindah ke Redis, Kafka, atau RabbitMQ, karena ketiganya bukan pengganti SMTP: broker hanya mengantarkan pesan ke pekerja, dan pekerja itu tetap harus mengirim email lewat SMTP atau API penyedia email. Bila nanti pengiriman perlu dibuat tahan gagal (coba ulang otomatis, tidak memperlambat webhook), pilihan yang paling sederhana untuk monolith ini adalah tabel outbox di PostgreSQL yang ditulis dalam transaksi yang sama dengan pelunasan, lalu dibaca oleh job latar.

## Pengujian

| Tingkat | Test | Yang dibuktikan |
| --- | --- | --- |
| Unit | `TestFetchHitMissInvalidate`, `TestFetchNegativeCaching`, `TestFetchCoalescesConcurrentMisses`, `TestFetchFailOpen`, `TestFetchCallerCancelDoesNotCancelLoad`, `TestTrackAndInvalidateSet`, `TestJitterStaysWithinTenPercent` | Perilaku cache-aside, penanda tidak ditemukan, singleflight, fail-open, dan jitter |
| Unit | `TestRedisCircuitBreaker`, `TestNewRedisRejectsBadConfig`, `TestRedisConfig` | Breaker, penolakan `redis://` di production, dan password tidak bocor di pesan galat |
| Unit | `TestSeatMapCacheKeepsLazyExpiry`, `TestPublishInvalidatesNegativeCache`, `TestZoneChangedAfterCommitOnly`, `TestSessionCacheRevocation` (auth), `TestRateLimiterUsesSharedThenFallsBack` | Lazy expiry tetap berlaku, invalidasi hanya setelah commit, pencabutan session, dan fallback limiter |
| Integrasi | Seluruh suite berjalan dengan Redis tiruan (miniredis) | Cache tidak mengubah hasil test yang sudah ada |
| Integrasi | `TestCacheInvalidatedAfterHold`, `TestSessionCacheRevocation`, `TestRedisDownFailsOpen`, `TestRateLimitSharedAcrossInstances`, `TestRedisStore`, `TestRedisTokenBucket` | Peta kursi dan sisa kuota langsung berubah setelah hold, logout dan pencabutan langsung berlaku, Redis mati tidak menghentikan penjualan, dan rate limit dibagi dua instance |

Test integrasi untuk invalidasi diperiksa balik: bila invalidasi peta kursi atau session dimatikan, `TestCacheInvalidatedAfterHold` dan `TestSessionCacheRevocation` gagal.
