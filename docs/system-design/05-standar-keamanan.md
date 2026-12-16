# 05. Standar Keamanan

ZTix memegang uang pembeli, data pribadi (nama, email, nomor WhatsApp), dan tiket yang bisa ditukar menjadi akses masuk. Karena itu ada tiga hal yang paling dijaga, yaitu pembayaran yang tidak bisa dipalsukan, tiket yang tidak bisa digandakan, dan data pribadi yang tidak bocor.

Dokumen ini dibagi menjadi dua bagian. Bagian pertama berisi kontrol yang **sudah ada** di boilerplate beserta lokasi kode dan test-nya. Bagian kedua berisi hal yang **wajib** dikerjakan sebelum ZTix dipakai untuk transaksi sungguhan. Acuan utamanya OWASP Top 10:2025 dan OWASP Cheat Sheet Series.

## Pemetaan ke OWASP Top 10:2025

| Risiko | Kontrol di ZTix | Lokasi |
| --- | --- | --- |
| A01 Broken Access Control | Role dicek per endpoint. Setiap data dicek kepemilikannya (order milik pembeli, event milik penyelenggara, petugas hanya untuk event yang ditugaskan). Data milik orang lain dijawab 404 agar keberadaan ID tidak bocor. Daftar order untuk admin hanya melayani status NEEDS_REFUND, sehingga data pribadi pembeli lain tidak ikut terbuka. | `httpapi.requireRole`, `order.Service.Get`, `event.Service.owned`, `TicketRepository.IsStaffOfEvent`, `admin.Service.Orders` |
| A02 Security Misconfiguration | Konfigurasi menolak key Xendit yang tidak cocok dengan lingkungan (test di development, live di production), cookie tanpa Secure, dan `PUBLIC_BASE_URL` non-HTTPS di production. Tidak ada endpoint simulasi pembayaran. Header keamanan dipasang di semua respons. | `config.Load`, `httpapi.securityHeaders` |
| A03 Software Supply Chain Failures | Backend hanya punya satu dependency (driver PostgreSQL). Frontend memakai lockfile. | `go.mod`, `frontend/package-lock.json` |
| A04 Cryptographic Failures | Password PBKDF2-HMAC-SHA256 600.000 iterasi. Token session dan QR 256 bit dari `crypto/rand`. Hanya hash token session yang disimpan. | `auth`, `idgen`, `ticket` |
| A05 Injection | Semua query memakai parameter (`$1`, `$2`). Tidak ada SQL yang disusun dari string input. Frontend tidak memakai `dangerouslySetInnerHTML` dan CSP melarang script inline. | `store/postgres`, CSP |
| A06 Insecure Design | Hold atomik dengan kunci baris, batas tiket per order, `Idempotency-Key` pada pembuatan order, cadangan pembayaran agar satu order hanya punya satu tagihan Xendit, constraint database sebagai pengaman terakhir. | `inventory`, `order`, `payment`, migrasi |
| A07 Authentication Failures | Rate limit login, pesan error yang sama untuk email salah dan password salah, perbandingan hash dengan waktu tetap, session dibuat baru setiap login. | `auth.Login`, `httpapi.limit` |
| A08 Software or Data Integrity Failures | Notifikasi pembayaran diverifikasi signature dan nominalnya. Frontend disajikan dari binary yang sama, tanpa script dari CDN. | `payment.HandleNotification` |
| A09 Security Logging & Alerting Failures | Log terstruktur dengan request ID. Notifikasi pembayaran mentah disimpan. Aksi admin masuk `audit_logs`. | `httpapi.requestLog`, `payment_notifications`, `audit_logs` |
| A10 Mishandling of Exceptional Conditions | Panic ditangkap dan dijawab 500 generik. Error internal tidak dikirim ke klien. Transaksi selalu rollback bila gagal di tengah jalan. | `httpapi.requestLog`, `httpapi.fail`, `postgres.WithinTx` |

## Kontrol yang sudah ada

### Autentikasi dan password

- Password di-hash dengan PBKDF2-HMAC-SHA256, 600.000 iterasi, salt acak 16 byte, keluaran 32 byte. Angka ini sesuai rekomendasi OWASP Password Storage Cheat Sheet untuk PBKDF2-HMAC-SHA256. Format simpannya `pbkdf2-sha256$<iterasi>$<salt>$<hash>`, sehingga jumlah iterasi bisa dinaikkan nanti tanpa merusak hash lama.
- PBKDF2 dipilih karena tersedia di standard library Go 1.24. OWASP menempatkan Argon2id sebagai pilihan pertama. Bila nanti dependency `golang.org/x/crypto` diizinkan, ganti ke Argon2id dan lakukan rehash saat pengguna login berikutnya.
- Hash dengan iterasi di bawah 100.000 ditolak saat verifikasi, untuk mencegah penurunan parameter lewat data yang dimanipulasi.
- Login dengan email yang tidak terdaftar tetap menjalankan PBKDF2 terhadap hash dummy, sehingga waktu respons tidak membocorkan email mana yang terdaftar.
- Panjang password 10–128 karakter. Batas atas mencegah input sangat panjang dipakai untuk membebani CPU.
- Registrasi publik hanya boleh memilih role BUYER atau ORGANIZER. Akun ADMIN dan CHECKIN_STAFF tidak bisa dibuat lewat API publik.
- Penyelenggara yang belum diverifikasi admin tidak bisa memakai endpoint penyelenggara (FR-02).
- Login dan pendaftaran pembeli dengan Google memakai authorization code, cookie `state` HttpOnly, PKCE, dan nonce. Backend memverifikasi tanda tangan ID token, issuer, audience, masa berlaku, nonce, serta email terverifikasi sebelum membuat session. Identitas Google disimpan sebagai subject unik, bukan access token.
- OAuth Google hanya aktif bila `GOOGLE_OAUTH_CLIENT_ID` dan `GOOGLE_OAUTH_CLIENT_SECRET` terisi. Rahasia disimpan di environment/secret manager; callback bawaan adalah `/api/auth/google/callback` dan harus didaftarkan di Google Cloud Console.

Test: `TestHashAndVerifyPassword`, `TestVerifyRejectsWeakOrMalformed`, `TestValidatePassword`.

### Session dan cookie

- Session disimpan di server. Cookie hanya berisi token acak 256 bit, dan database hanya menyimpan SHA-256 dari token itu. Kalau isi tabel `sessions` bocor, token aslinya tetap tidak diketahui.
- Atribut cookie adalah `HttpOnly`, `SameSite=Lax`, `Path=/`, dan `Secure` di production. Di production nama cookie memakai prefix `__Host-`, yang memaksa browser hanya menerima cookie dengan Secure, Path=/, dan tanpa Domain.
- Masa berlaku bawaan 12 jam (`SESSION_TTL`). Session kedaluwarsa dihapus otomatis setiap jam.
- Logout menghapus session di server sekaligus cookie di browser.
- Frontend tidak menyimpan token apa pun di `localStorage` atau `sessionStorage`.

### CSRF

ZTix memakai synchronizer token. Token CSRF dibuat bersama session, dikirim ke frontend lewat `GET /api/auth/session`, disimpan di memori JavaScript, lalu dikirim lagi lewat header `X-CSRF-Token` pada setiap request yang mengubah data. Server membandingkannya dengan waktu tetap.

Selain itu, semua request yang mengubah data wajib memakai `Content-Type: application/json`. Form HTML dari situs lain tidak bisa mengirim tipe ini tanpa preflight CORS, dan ZTix tidak membuka CORS sama sekali. Aturan ini juga melindungi endpoint login dan registrasi yang belum punya session.

Webhook pembayaran adalah satu-satunya pengecualian, dan keasliannya dijamin oleh signature (lihat 04-pembayaran.md).

Test: `TestCSRFRejectsMissingTokenAndForm`.

### Header keamanan

| Header | Nilai | Tujuan |
| --- | --- | --- |
| `Content-Security-Policy` | `default-src 'self'; script-src 'self'; style-src 'self'; img-src 'self' data: https://api.Xendit.com https://api.xendit.co; connect-src 'self'; object-src 'none'; base-uri 'self'; form-action 'self'; frame-ancestors 'none'` | Mencegah XSS memuat script asing dan mencegah halaman dibingkai situs lain |
| `Strict-Transport-Security` | `max-age=31536000; includeSubDomains` (hanya bila Secure) | Memaksa HTTPS (NFR-04) |
| `X-Content-Type-Options` | `nosniff` | Mencegah browser menebak tipe file |
| `Referrer-Policy` | `strict-origin-when-cross-origin` | Path dan ID order tidak bocor ke situs lain |
| `X-Frame-Options` | `DENY` | Cadangan untuk browser lama (clickjacking) |
| `Permissions-Policy` | `camera=(self), microphone=(), geolocation=()` | Kamera hanya untuk pemindai QR check-in |
| `Cross-Origin-Opener-Policy` | `same-origin` | Isolasi jendela |
| `Cache-Control` | `no-store` untuk `/api/*` | Data order dan tiket tidak tersimpan di cache bersama |

Karena CSP melarang style inline, semua gaya frontend ditulis di file CSS. Satu-satunya pengecualian adalah atribut `style` yang diatur React lewat DOM (misalnya `gridTemplateColumns` pada peta kursi). CSP `style-src 'self'` tidak memblokir perubahan style lewat CSSOM, tetapi memblokir tag `<style>` dan atribut `style` di HTML mentah.

Test: `TestSecurityHeaders`.

### Validasi input dan batas ukuran

- Body JSON dibatasi 1 MiB untuk API biasa, sekitar 2,7 MiB untuk unggah gambar (denah 2 MB dalam base64), dan 64 KiB untuk webhook (`http.MaxBytesReader`).
- `DisallowUnknownFields` menolak field yang tidak dikenal, sehingga klien tidak bisa menyelipkan field seperti `status` atau `total`.
- Harga, total, dan biaya layanan **selalu dihitung di server** dari data zona. Frontend hanya mengirim ID kursi atau jumlah tiket.
- Nomor WhatsApp divalidasi dengan pola `^\+?[0-9]{9,15}$`, email dicek strukturnya, nama dibatasi 100 karakter.
- Layout grid dibatasi maksimal 100 × 100 dan hanya menerima karakter `R`, `V`, `.`, `X`, `S`. Sel `S` digabung menjadi paling banyak 10 persegi panggung per zona.

### Rate limiting

| Endpoint | Batas | Kunci |
| --- | --- | --- |
| Login, registrasi, dan OAuth Google | 10 per menit, burst 5 | IP |
| Membuat order | 20 per menit, burst 5 | ID pengguna |
| Check-in | 120 per menit, burst 30 | ID petugas |
| Membuat akun petugas | 20 per jam, burst 20 | ID penyelenggara |

Rate limiter memakai token bucket. Bila `REDIS_URL` diisi, bucket disimpan di Redis lewat skrip Lua atomik sehingga batasnya berlaku untuk semua instance; bila Redis galat atau tidak dikonfigurasi, bucket di memori per instance dipakai (08-cache-redis.md). Bucket di memori hanya dibuang setelah terisi penuh kembali, sehingga batas per jam tidak ter-reset hanya karena kuncinya diam beberapa menit. Bila aplikasi berada di belakang reverse proxy, isi `TRUSTED_PROXY_HEADER` (misalnya `X-Forwarded-For`). Aplikasi mengambil entri **paling kanan** dari header itu, yaitu entri yang ditambahkan proxy sendiri, karena entri di sebelah kiri bisa dikarang klien. Pengaturan ini hanya benar untuk satu lapis proxy.

Test: `TestClientIPIgnoresSpoofedForwardedFor`, `TestRateLimiterBlocksBurst`, `TestHourlyLimiterSurvivesSweep`, `TestRateLimiterUsesSharedThenFallsBack`, `TestRateLimitSharedAcrossInstances`.

### Tiket dan check-in

- Token QR berisi 32 byte acak (256 bit) dalam base64url, melebihi syarat minimal 128 bit pada NFR-04. Token tidak berisi data pembeli, sehingga QR yang tersebar tidak membocorkan identitas.
- Pemakaian tiket bersifat atomik (`UPDATE tickets SET status='USED' WHERE ... AND status='ACTIVE' RETURNING ...`) dan `check_ins.ticket_id` unik. Dua petugas yang memindai QR yang sama pada saat bersamaan tetap hanya menghasilkan satu check-in (AC-04).
- Petugas hanya bisa memvalidasi tiket untuk event tempat dia ditugaskan.
- Setiap pindaian dicatat di `checkin_logs` tanpa token QR. Untuk tiket event lain (`WRONG_EVENT`) dan QR yang tidak dikenal, ID tiket tidak disimpan, sehingga penyelenggara tidak bisa melihat tiket milik event lain lewat log.

Test: `TestQRTokenEntropy`, `TestCheckInWritesLogForRejectedScan`, `TestRemovedStaffCannotCheckIn`.

### Akun petugas yang dibuat Event Partner

- Role akun ditetapkan server sebagai `CHECKIN_STAFF`. Body hanya menerima nama, email, dan password, dan repository menulis role secara tetap di SQL, sehingga endpoint ini tidak bisa dipakai membuat akun admin atau penyelenggara.
- Password mengikuti aturan registrasi (10 sampai 128 karakter, PBKDF2) dan tidak pernah dikembalikan atau dicatat. Audit log hanya menyimpan ID akun dan ID event.
- Mencabut penugasan terakhir menghapus semua session petugas itu, sehingga perangkat yang tertinggal di pintu masuk tidak bisa dipakai lagi.

Test: `TestCreateStaffAccountRoleFixed`, `TestCreateStaffAccountBodyRejectsRole`, `TestCreateStaffAccountValidation`, `TestRemoveStaffRevokesSessionsWhenUnassigned`.

### Gambar event di bucket (banner dan denah)

- Banner dan denah disimpan di dua bucket Supabase Storage yang **privat** (`event-banner` dan `event-denah`) dan diakses backend lewat protokol S3 dengan tanda tangan AWS SigV4. Browser tidak pernah menghubungi Supabase; gambar disajikan ulang dari origin ZTix, sehingga CSP `img-src` tidak dilonggarkan dan gambar event draft hanya terlihat oleh penyelenggaranya.
- Access key S3 hanya dibaca dari `backend/.env` (`SUPABASE_ACCESS_KEY_ID`, `SUPABASE_SECRET_ACCESS_KEY`) dan tidak pernah dikirim ke frontend, dicatat ke log, atau dimasukkan ke variabel `VITE_`. Key ini punya akses penuh ke Storage proyek, jadi perlakukan sama dengan password database.
- Jenis berkas dikenali dari isinya (JPEG atau PNG saja, SVG ditolak), dimensi diperiksa dari header sebelum gambar didekode penuh untuk mencegah decompression bomb, lalu gambar disimpan ulang oleh server sehingga metadata EXIF seperti lokasi GPS ikut terbuang.
- Nama objek dibuat server (`events/<event_id>/<uuid>.jpg`) dan dibatasi `CHECK` di tabel `event_media`, sehingga nama berkas dari pengguna tidak pernah menjadi path di bucket.
- Bucket dipanggil di luar transaksi database. Kegagalan bucket dijawab `503 STORAGE_UNAVAILABLE` dengan pesan umum, sedangkan kode error S3 hanya masuk log.

Test: `TestParseImageRejectsBadInput`, `TestParseImageStripsMetadata`, `TestMediaVisibilityAndObjectLifecycle`, `TestS3PutGetDelete`, `TestBannerUploadServeAndVisibility`.

### Cache Redis

- Redis hanya cache tampilan dan rate limiter; hold, pembayaran, dan check-in tetap diputuskan PostgreSQL (08-cache-redis.md).
- `REDIS_URL` memuat password dan diperlakukan sama dengan `DATABASE_URL`. Production wajib `rediss://` kecuali Redis di localhost, dan pesan galat konfigurasi tidak menyertakan URL.
- Cache session memakai hash token sebagai kunci dan tidak menyimpan hash password. Logout, pencabutan petugas, dan verifikasi penyelenggara langsung menghapus cache session.
- Kunci rate limit memakai hash IP atau ID pengguna, sehingga alamat IP tidak tersimpan apa adanya.

Test: `TestRedisConfig`, `TestSessionCacheRevocation`, `TestRedisTokenBucket`, `TestRateLimitSharedAcrossInstances`.

### Ekspor CSV data pembeli (FR-16)

- Hanya penyelenggara pemilik event yang bisa mengunduh. Kepemilikan diperiksa sebelum header unduhan dikirim, sehingga event milik orang lain tetap dijawab `404` biasa dan role lain dijawab `403`.
- Setiap unduhan dicatat di `audit_logs` dengan aksi `export.tickets` atau `export.sales`, ID penyelenggara, dan ID event. Bila audit gagal ditulis, unduhan ditolak, sehingga tidak ada ekspor data pribadi yang tidak tercatat.
- Isi file dibatasi seperlunya: nama dan email pemesan ikut, sedangkan nomor WhatsApp tidak. Satu file paling banyak 200.000 baris.
- Sel yang diawali `=`, `+`, `-`, `@`, tab, atau CR diberi awalan `'` (CSV injection). Nama pemesan berasal dari input pengguna, jadi tanpa ini spreadsheet penyelenggara bisa menjalankan rumus kiriman pembeli.

Test: `TestExportTicketsOwnerOnly`, `TestBeginExportAudits`, `TestCSVSafe`, `TestExportCSV`.

### Email e-ticket (FR-13)

- Email dikirim lewat SMTP dengan pustaka standar Go dan hanya setelah transaksi database selesai, karena pengiriman adalah panggilan ke sistem eksternal.
- Koneksi wajib terenkripsi: port 465 memakai TLS langsung, port lain wajib STARTTLS, dan sertifikat server diverifikasi. Koneksi tanpa TLS hanya diizinkan ke `localhost` di luar production, misalnya untuk Mailpit saat development.
- Alamat penerima divalidasi dengan `net/mail` dan CR/LF dibuang dari subjek, sehingga data pemesan tidak bisa menyisipkan header seperti `Bcc`.
- Email tidak memuat QR. Isinya hanya daftar tiket dan tautan ke halaman Tiket Saya, sehingga email yang diteruskan atau bocor tidak bisa dipakai untuk masuk venue.
- `SMTP_PASSWORD` hanya dibaca dari `backend/.env`. Galat SMTP yang dicatat hanya memuat kode respons, tanpa alamat email penerima.

Test: `TestSMTPSenderDeliversTicketEmail`, `TestSMTPSenderRefusesUnsafeInput`, `TestMailConfig`.

### Pengiriman e-ticket lewat WhatsApp (FR-13)

- WhatsApp dikirim lewat WhatsApp Cloud API resmi Meta dengan pustaka standar Go, juga hanya setelah transaksi database selesai. Tidak ada penyedia pihak ketiga tidak resmi yang menyimpan nomor pembeli.
- Pesan memakai template yang disetujui Meta. Seperti email, isinya hanya nama, kode order, daftar tiket, dan tautan Tiket Saya, tanpa QR.
- Parameter template dibersihkan dari baris baru dan tab, lalu dipotong, sehingga data pemesan tidak bisa mengubah bentuk pesan.
- `WHATSAPP_ACCESS_TOKEN` hanya dibaca dari `backend/.env` dan dikirim di header `Authorization`, tidak pernah di URL. Galat yang dicatat hanya memuat status HTTP dan kode galat Meta, tanpa nomor tujuan, isi pesan, token, atau teks galat dari Meta (yang bisa memuat nomor).
- `WHATSAPP_API_BASE` wajib HTTPS di production, sehingga token tidak bisa terkirim lewat koneksi tanpa enkripsi karena salah konfigurasi.

Test: `TestWhatsAppSenderSendsTemplate`, `TestWhatsAppSenderErrorsHideSecrets`, `TestWhatsAppNumber`, `TestTemplateParam`, `TestWhatsAppConfig`.

### Penandaan refund selesai (T1, W-03)

- Endpoint `POST /api/admin/orders/{id}/refunded` hanya untuk role ADMIN, memakai CSRF token, dan tidak memindahkan uang. Dana tetap dikembalikan lewat dashboard Xendit, dan ZTix hanya mencatat nomor referensinya.
- Perubahan status diawali `SELECT ... FOR UPDATE`, hanya berlaku dari `NEEDS_REFUND`, dan memakai UPDATE bersyarat. Penandaan kedua tidak menimpa referensi pertama, dan setiap penandaan tercatat di `audit_logs`.
- Notifikasi lunas untuk order `REFUNDED` diabaikan, sehingga webhook yang dikirim ulang tidak bisa menerbitkan tiket untuk order yang dananya sudah dikembalikan.

Test: `TestMarkRefunded`, `TestMarkPaid_IgnoresRefundedOrder`, test integrasi `TestMarkRefundedFlow`.

### Penanganan error dan logging

- Error yang tidak dikenali dijawab `500` dengan pesan generik dan request ID. Detail error hanya masuk log server.
- Log request mencatat method, path, status, durasi, dan request ID. Query string, body, cookie, dan header Authorization **tidak** dicatat, karena bisa berisi token atau data pribadi.
- Alamat email dan nomor telepon disamarkan saat dicatat oleh `notification.LogSender`, yang dipakai bila `SMTP_*` atau `WHATSAPP_*` belum diisi.

## Wajib sebelum produksi

Bagian ini sengaja ditulis sebagai daftar periksa. Satu butir yang belum selesai cukup untuk menunda peluncuran.

### Infrastruktur dan rahasia

- [ ] HTTPS di reverse proxy dengan TLS 1.2 atau lebih baru. Arahkan HTTP ke HTTPS.
- [ ] `APP_ENV=production`, `COOKIE_SECURE=true`, dan `PUBLIC_BASE_URL` memakai `https://`.
- [ ] Bucket `event-banner` dan `event-denah` di Supabase berstatus privat (bukan public bucket).
- [ ] `XENDIT_SECRET_KEY`, `XENDIT_WEBHOOK_TOKEN`, `DATABASE_URL`, `REDIS_URL`, `SMTP_PASSWORD`, `WHATSAPP_ACCESS_TOKEN`, dan access key S3 Supabase disimpan di secret manager atau variabel lingkungan platform, tidak pernah di repo. Jalankan pemindai secret (misalnya gitleaks) di CI.
- [ ] Pengguna database untuk aplikasi tidak memiliki hak superuser. Pisahkan pengguna untuk migrasi bila memungkinkan.
- [ ] Koneksi ke database memakai `sslmode=verify-full` bila database berada di jaringan lain.
- [ ] Port PostgreSQL dan Redis tidak terbuka ke internet. Redis memakai password, TLS (`rediss://`), dan persistence dimatikan.

### Aplikasi

- [ ] Perintah CLI atau halaman admin untuk membuat akun ADMIN dan CHECKIN_STAFF. Perintah `seed` hanya untuk development dan menolak berjalan di production.
- [ ] Verifikasi email saat registrasi dan alur lupa password dengan token sekali pakai yang kedaluwarsa dalam 30 menit.
- [ ] Kunci sementara akun setelah sejumlah login gagal berturut-turut, sebagai pelengkap rate limit per IP.
- [ ] Antrean virtual atau proteksi bot untuk event besar (W-05), karena rate limit per pengguna belum cukup menahan bot dengan banyak akun.
- [ ] Isi `REDIS_URL` bila aplikasi dijalankan lebih dari satu instance, agar rate limit dibagi bersama (sudah didukung, lihat 08-cache-redis.md). Tanpa Redis, setiap instance punya batas sendiri.
- [ ] Rekonsiliasi pembayaran dengan Get Status API (lihat 04-pembayaran.md). Halaman admin untuk `NEEDS_REFUND` dan penandaan `REFUNDED` sudah ada.
- [ ] Token WhatsApp memakai System User dengan izin `whatsapp_business_messaging` saja, bukan token sementara 24 jam dari halaman API Setup atau token akun pribadi.
- [x] Pemindai kamera QR di halaman check-in. Android memakai BarcodeDetector bawaan browser, sedangkan iPhone dan browser lain memakai jsQR yang berjalan di Web Worker dari origin sendiri, sehingga CSP tidak perlu dilonggarkan. Gambar kamera tidak pernah dikirim ke server, hanya teks QR yang terbaca. Kamera hanya bisa dibuka di halaman https, izinnya dibatasi lewat `Permissions-Policy: camera=(self)`, dan input manual tetap tersedia sebagai cadangan.

### Data pribadi

ZTix menyimpan nama, email, dan nomor WhatsApp pembeli, yang termasuk data pribadi menurut UU No. 27 Tahun 2022 tentang Pelindungan Data Pribadi.

- [ ] Kebijakan privasi yang menjelaskan data apa yang dikumpulkan, untuk apa, dan berapa lama disimpan.
- [x] Data pembeli hanya bisa diekspor oleh penyelenggara event yang bersangkutan (FR-16), dan setiap ekspor dicatat di `audit_logs`.
- [ ] Jadwal penghapusan atau anonimisasi data pembeli setelah event selesai sesuai kebijakan retensi.
- [ ] Backup database dienkripsi dan aksesnya dibatasi (lihat 06-operasional.md).

### Rantai pasok dan pengujian

- [ ] Jalankan `govulncheck ./...` dan `npm audit --omit=dev` di CI. Perbarui dependency yang terkena kerentanan.
- [ ] Commit `go.sum` setelah `go mod tidy`, lalu pakai `npm ci` di CI dan Docker agar versi dependency sama persis dengan lockfile.
- [ ] Uji penetrasi ringan sebelum peluncuran, minimal untuk IDOR pada order dan tiket, CSRF, pemalsuan webhook, dan rebutan kursi.

## Referensi

- OWASP Top 10:2025: https://owasp.org/Top10/2025/
- OWASP Password Storage Cheat Sheet: https://cheatsheetseries.owasp.org/cheatsheets/Password_Storage_Cheat_Sheet.html
- OWASP Session Management Cheat Sheet: https://cheatsheetseries.owasp.org/cheatsheets/Session_Management_Cheat_Sheet.html
- OWASP Cross-Site Request Forgery Prevention Cheat Sheet: https://cheatsheetseries.owasp.org/cheatsheets/Cross-Site_Request_Forgery_Prevention_Cheat_Sheet.html
- OWASP HTTP Security Response Headers Cheat Sheet: https://cheatsheetseries.owasp.org/cheatsheets/HTTP_Headers_Cheat_Sheet.html
