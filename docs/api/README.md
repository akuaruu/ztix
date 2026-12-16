# Dokumentasi API ZTix

Kontrak lengkapnya ada di [`openapi.yaml`](openapi.yaml) (OpenAPI 3.1). File itu menjadi acuan untuk frontend, backend, dan pengujian. Dokumen ini menjelaskan aturan yang berlaku di semua endpoint, lalu merangkum endpoint per kelompok.

Untuk membaca kontraknya dengan tampilan yang lebih enak, buka https://editor.swagger.io lalu tempel isi `openapi.yaml`, atau buat halaman HTML statis dengan `npx @redocly/cli build-docs docs/api/openapi.yaml`.

## Menjaga kontrak tetap sama dengan kode

Test `TestOpenAPIMatchesRoutes` (`backend/internal/httpapi/contract_test.go`) membandingkan semua route di `api.go` dengan operasi di `openapi.yaml`. Kalau ada endpoint baru yang belum dicatat, atau endpoint di kontrak yang sudah dihapus dari kode, test ini gagal. Bentuk body dan respons belum dicek otomatis, sehingga setiap perubahan DTO di `handlers.go` wajib diikuti perubahan di `openapi.yaml` dan `frontend/src/api/types.ts` dalam commit yang sama.

## Aturan umum

| Hal | Aturan |
| --- | --- |
| Base URL | Origin yang sama dengan frontend. Semua endpoint API diawali `/api`. |
| Format | JSON UTF-8. Request yang mengubah data wajib `Content-Type: application/json`, bila tidak akan ditolak 415. |
| Field tidak dikenal | Ditolak 400, kecuali pada webhook pembayaran. |
| Ukuran body | Maksimal 1 MiB, atau 64 KiB untuk webhook. |
| ID | UUID v4 dalam bentuk string. |
| Uang | Bilangan bulat dalam rupiah penuh, tanpa desimal. Contoh `150000` berarti Rp150.000. |
| Waktu | RFC 3339 dalam UTC, misalnya `2027-01-06T12:00:00Z`. Frontend yang mengubah ke zona waktu pengguna. |
| Bahasa pesan | Field `message` pada error berbahasa Indonesia dan boleh ditampilkan ke pengguna. Logika frontend memakai field `error`. |
| Cache | Semua respons `/api/*` memakai `Cache-Control: no-store`. |
| Pelacakan | Setiap respons membawa header `X-Request-ID`. Sertakan nilainya saat melaporkan error. |

## Autentikasi dan CSRF

ZTix memakai session di server dengan cookie HttpOnly. Frontend tidak pernah membaca atau menyimpan token session.

1. `POST /api/auth/login` mengirim cookie session lewat `Set-Cookie` dan mengembalikan `csrfToken` di body.
2. Saat halaman dimuat ulang, frontend memanggil `GET /api/auth/session` untuk mendapatkan data pengguna dan `csrfToken` lagi.
3. Setiap request `POST` dan `DELETE` dari pengguna yang sudah login wajib membawa header `X-CSRF-Token` berisi token tersebut. Token disimpan di memori JavaScript saja.
4. `POST /api/auth/logout` menghapus session di server dan cookie di browser.

Nama cookie `ztix_session` di development dan `__Host-ztix_session` di production. Atribut cookie adalah HttpOnly, SameSite=Lax, Path=/, dan Secure di production. Masa berlaku session 12 jam.

Contoh dengan curl:

```bash
# login, simpan cookie ke file
curl -s -c jar.txt -H 'Content-Type: application/json' \
  -d '{"email":"buyer@ztix.local","password":"ZTix-dev-12345"}' \
  http://localhost:8080/api/auth/login
# ambil csrfToken dari respons di atas, lalu:
curl -s -b jar.txt -H 'Content-Type: application/json' -H "X-CSRF-Token: $CSRF" \
  -d '{"zoneId":"<id zona>","selection":{"quantity":2}}' \
  http://localhost:8080/api/orders
```

## Hak akses per role

| Kelompok endpoint | Tanpa login | BUYER | ORGANIZER | ADMIN | CHECKIN_STAFF |
| --- | --- | --- | --- | --- | --- |
| `/api/auth/register`, `/login` | ya | ya | ya | ya | ya |
| `/api/events`, `/api/zones/{id}/seats` | ya | ya | ya | ya | ya |
| `/api/orders/*`, `/api/me/tickets`, `/api/me/orders` | | ya | | | |
| `/api/organizer/*` | | | ya, setelah diverifikasi | | |
| `/api/admin/*` | | | | ya | |
| `/api/checkin`, `/api/checkin/events` | | | | | ya, hanya event yang ditugaskan |
| `/api/webhooks/payment` | server gateway, dicek lewat signature | | | | |

Data milik pengguna lain selalu dijawab 404, sehingga keberadaan ID orang lain tidak bisa ditebak.

## Format error

Semua error memakai bentuk yang sama:

```json
{ "error": "INVALID_STATE", "message": "status order tidak valid untuk aksi ini" }
```

Satu-satunya tambahan adalah rebutan kursi, yang menyertakan daftar kursi yang gagal:

```json
{ "error": "SEAT_UNAVAILABLE", "message": "sebagian kursi sudah tidak tersedia", "unavailableSeats": ["<id kursi>"] }
```

| HTTP | `error` | Arti |
| --- | --- | --- |
| 400 | `INVALID_INPUT` | Input tidak valid, field tidak dikenal, atau melebihi batas tiket per order |
| 401 | `UNAUTHENTICATED` | Belum login atau session kedaluwarsa |
| 401 | `INVALID_CREDENTIALS` | Email atau password salah |
| 403 | `FORBIDDEN` | Role tidak sesuai, atau petugas tidak ditugaskan ke event itu |
| 403 | `ORGANIZER_NOT_VERIFIED` | Penyelenggara belum diverifikasi admin |
| 403 | `CSRF` | Header `X-CSRF-Token` tidak ada atau salah |
| 404 | `NOT_FOUND` | Data tidak ada, bukan milik pengguna, atau endpoint tidak ada |
| 409 | `SEAT_UNAVAILABLE` | Sebagian kursi sudah diambil order lain (E1). Muat ulang peta kursi |
| 409 | `QUOTA_INSUFFICIENT` | Sisa kuota zona berdiri tidak cukup |
| 409 | `NOT_ON_SALE` | Event belum atau sudah tidak dijual |
| 409 | `INVALID_STATE` | Status data tidak mengizinkan aksi ini |
| 409 | `EMAIL_TAKEN` | Email sudah terdaftar |
| 410 | `HOLD_EXPIRED` | Waktu hold sudah habis saat checkout |
| 415 | `UNSUPPORTED_MEDIA_TYPE` | Content-Type bukan `application/json` |
| 429 | `RATE_LIMITED` | Terlalu banyak permintaan. Tunggu sesuai header `Retry-After` |
| 500 | `INTERNAL` | Kesalahan server. Detailnya hanya ada di log |
| 503 | `NOT_READY` | Database tidak bisa dihubungi (khusus `/readyz`) |

## Rate limit

| Endpoint | Batas | Kunci |
| --- | --- | --- |
| `POST /api/auth/register`, `POST /api/auth/login`, `GET /api/auth/google/*` | 10 per menit, burst 5 | IP |
| `POST /api/orders` | 20 per menit, burst 5 | ID pengguna |
| `POST /api/checkin` | 120 per menit, burst 30 | ID petugas |
| `POST /api/organizer/events/{id}/staff/accounts` | 20 per jam, burst 20 | ID penyelenggara |

Bucket rate limit hanya dibuang dari memori setelah terisi penuh kembali, sehingga batas per jam tidak ter-reset hanya karena pengguna menunggu beberapa menit.

## Daftar endpoint

### Sistem dan auth

| Method | Path | Keterangan |
| --- | --- | --- |
| GET | `/healthz` | Proses hidup |
| GET | `/readyz` | Siap melayani, termasuk database |
| POST | `/api/auth/register` | Daftar sebagai BUYER atau ORGANIZER (FR-01) |
| POST | `/api/auth/login` | Login |
| GET | `/api/auth/google/start` | Mulai login atau daftar pembeli dengan Google |
| GET | `/api/auth/google/callback` | Callback OAuth Google, membuat session setelah verifikasi |
| POST | `/api/auth/logout` | Logout |
| GET | `/api/auth/session` | Pengguna aktif dan token CSRF |

### Pembeli

| Method | Path | Keterangan |
| --- | --- | --- |
| GET | `/api/events` | Event tayang (FR-06) |
| GET | `/api/events/{id}` | Detail event dan zona (FR-06) |
| GET | `/api/events/{id}/banner` | Gambar banner event. Publik untuk event tayang, hanya pemilik untuk event lain |
| GET | `/api/zones/{id}/seats` | Peta kursi dengan status terkini (FR-07) |
| POST | `/api/orders` | Hold kursi atau kuota, membuat order (FR-08, FR-09) |
| GET | `/api/orders/{id}` | Status order, dipanggil ulang tiap 5 detik di halaman checkout |
| POST | `/api/orders/{id}/checkout` | Data pemesan dan metode bayar (FR-10) |
| GET | `/api/orders/{id}/payment` | Instruksi bayar terakhir |
| POST | `/api/orders/{id}/cancel` | Batalkan sebelum bayar (FR-12) |
| GET | `/api/me/tickets` | E-ticket ber-QR (FR-13) |
| GET | `/api/me/orders?page=&pageSize=&status=` | Riwayat transaksi per halaman, termasuk yang menunggu bayar, kedaluwarsa, dan gagal |

### Payment gateway

| Method | Path | Keterangan |
| --- | --- | --- |
| POST | `/api/webhooks/payment` | Notifikasi Xendit (FR-11). Lihat `docs/system-design/04-pembayaran.md` |

### Petugas check-in

| Method | Path | Keterangan |
| --- | --- | --- |
| POST | `/api/checkin` | Validasi QR (FR-14). Tiket tidak valid dijawab 200 dengan `valid=false`. Setiap pindaian dicatat untuk monitoring |
| GET | `/api/checkin/events` | Event tayang tempat petugas ditugaskan, untuk pilihan di pemindai |

### Penyelenggara

| Method | Path | Keterangan |
| --- | --- | --- |
| GET | `/api/organizer/events` | Semua event milik sendiri |
| POST | `/api/organizer/events` | Buat event berstatus DRAFT (FR-03) |
| GET | `/api/organizer/events/{id}` | Detail event, zona, dan angka penjualan |
| POST | `/api/organizer/events/{id}/zones/seated` | Zona kursi dari layout grid atau template (FR-04, FR-05) |
| POST | `/api/organizer/events/{id}/zones/standing` | Zona berdiri berbasis kuota |
| POST | `/api/organizer/events/{id}/submit` | Ajukan ke admin |
| PUT | `/api/organizer/events/{id}/banner` | Unggah atau ganti banner (JPEG/PNG, maks 600 KB) |
| DELETE | `/api/organizer/events/{id}/banner` | Hapus banner |
| GET | `/api/organizer/events/{id}/staff` | Petugas event beserta jumlah pindaiannya |
| POST | `/api/organizer/events/{id}/staff` | Tugaskan akun petugas yang sudah ada (idempoten) |
| POST | `/api/organizer/events/{id}/staff/accounts` | Buat akun petugas baru dan langsung tugaskan (US-08) |
| DELETE | `/api/organizer/events/{id}/staff/{userId}` | Cabut penugasan petugas |
| GET | `/api/organizer/events/{id}/checkins` | Monitoring check-in: progres dan 200 pindaian terbaru |
| GET | `/api/organizer/orders?eventId=&page=&pageSize=&status=&q=` | Transaksi per halaman untuk event milik sendiri, dengan pencarian dan ringkasan pendapatan |
| GET | `/api/organizer/events/{id}/stats` | Statistik penjualan per zona (FR-15) |
| GET | `/api/organizer/events/{id}/export/tickets.csv` | Unduhan CSV data pembeli per tiket lunas, tanpa nomor WhatsApp (FR-16). Jawabannya `text/csv` ber-BOM, waktu dalam WIB, dan setiap unduhan dicatat di audit log |
| GET | `/api/organizer/events/{id}/export/sales.csv` | Unduhan CSV penjualan per zona dengan baris Total (FR-16) |
| GET | `/api/organizer/templates` | Template layout milik sendiri (FR-05) |
| GET | `/api/organizer/zones/{zoneId}/seats` | Peta kursi zona sendiri, apa pun status event-nya |
| POST | `/api/organizer/zones/{zoneId}/seats/{seatId}/block` | Blokir atau buka blokir kursi (AS-08) |

### Admin

| Method | Path | Keterangan |
| --- | --- | --- |
| GET | `/api/admin/organizers?verified=false` | Penyelenggara yang menunggu verifikasi |
| POST | `/api/admin/organizers/{id}/verify` | Verifikasi penyelenggara (FR-02) |
| GET | `/api/admin/events?status=PENDING_REVIEW` | Event yang menunggu review |
| POST | `/api/admin/events/{id}/review` | Setujui atau kembalikan ke draft (FR-02) |
| GET | `/api/admin/orders?status=NEEDS_REFUND` | Order yang perlu refund manual (T1, W-03). `status=REFUNDED` untuk riwayat yang sudah direfund |
| POST | `/api/admin/orders/{id}/refunded` | Mencatat refund yang sudah diproses di dashboard Xendit dengan nomor referensinya. Tidak memindahkan uang |

## Transaksi, petugas, dan monitoring check-in

Kelompok endpoint ini melayani halaman Transaksi pembeli, halaman Transaksi dan Petugas milik Event Partner, serta pemindai petugas.

### Transaksi real-time

Frontend memperbarui daftar transaksi dengan polling, bukan WebSocket. `GET /api/me/orders` dipanggil tiap 5 detik selama ada order `AWAITING_PAYMENT`, dan tiap 30 detik bila tidak ada. `GET /api/organizer/orders` dipanggil tiap 10 detik. Polling berhenti saat tab tidak terlihat. Kedua respons membawa `serverTime`, sehingga hitung mundur sisa waktu bayar tidak bergantung pada jam perangkat (FR-08).

Setiap order membawa `method` dari pembayaran terakhir (`null` bila pembeli belum memilih), `paidAt`, dan `seatLabels` (kosong untuk zona berdiri). Respons Event Partner menambah `buyerName` dan `buyerEmail`. Bila pembeli belum checkout, nilainya diambil dari akun pembeli. Nomor WhatsApp pembeli tidak pernah dikirim di daftar ini.

Order yang `holdExpiresAt`-nya sudah lewat bisa masih berstatus `AWAITING_PAYMENT` sampai disapu job hold expiry, dan frontend menampilkannya sebagai "Waktu habis".

### Pagination, filter, dan pencarian

Kedua daftar transaksi dibagi per halaman di server, sehingga event besar tidak mengirim ribuan baris sekaligus. Parameter dan aturannya:

- `page` mulai dari 1 (bawaan 1, maksimal 10.000) dan `pageSize` antara 1 sampai 100 (bawaan 20). Nilai yang bukan bilangan bulat positif atau di luar batas dijawab 400. Halaman di luar jangkauan tidak dianggap galat, melainkan menghasilkan `orders` kosong, karena data bisa berkurang di antara dua kali polling.
- `status` boleh berisi beberapa status yang dipisah koma, misalnya `?status=FAILED,CANCELLED`, atau diulang. Kosong berarti semua status, dan status yang tidak dikenal dijawab 400.
- `q` hanya untuk Event Partner. Server mencari potongan teks, tanpa membedakan huruf besar dan kecil, di kode order, nama pembeli, dan email pembeli. Panjang maksimal 100 karakter, dan karakter seperti `%` atau `_` dicari apa adanya karena pencarian memakai `strpos`, bukan `LIKE`.
- Urutan selalu sama: order `AWAITING_PAYMENT` di atas, lalu yang terbaru, dengan `id` sebagai pemutus seri agar urutan stabil antarhalaman.

Respons membawa `page`, `pageSize`, `total`, `totalPages`, dan `counts`. `total` mengikuti filter `status` (dan `q`), sedangkan `counts` menghitung order per status tanpa filter `status`, sehingga angka pada tombol filter tetap lengkap dan frontend bisa memutuskan kecepatan polling dari `counts.AWAITING_PAYMENT`. Respons Event Partner juga membawa `summary` berisi `revenue` (subtotal order lunas, tanpa biaya layanan) dan `ticketsSold`. Ringkasan ini dihitung dari semua order lunas pada event yang dipilih, tidak terpengaruh `status`, `q`, maupun halaman.

Di frontend, halaman, ukuran halaman, filter, dan kata pencarian disimpan di query string (`?page=2&size=50&status=paid&q=...`), sehingga tautan bisa dibagikan. Mengganti filter, ukuran, event, atau kata pencarian mengembalikan daftar ke halaman 1.

## Idempotensi pesanan dan pembayaran

`POST /api/orders` menerima header `Idempotency-Key` (16 sampai 128 karakter `A-Z a-z 0-9 _ -`). Frontend membuat kunci acak untuk setiap pilihan kursi atau jumlah tiket, lalu memakainya lagi selama pilihan tidak berubah. Permintaan kedua dengan kunci dan isi yang sama, termasuk yang datang bersamaan, tidak menahan kursi atau kuota lagi dan menerima order yang sudah ada dengan status 200 serta header `Idempotent-Replayed: true`. Kunci yang sama untuk isi berbeda dijawab `422 IDEMPOTENCY_KEY_REUSED`. Tanpa header, setiap permintaan membuat order baru seperti sebelumnya.

`POST /api/orders/{id}/checkout` hanya membuat satu tagihan Xendit per order walaupun dipanggil serentak dari beberapa tab. Permintaan yang datang saat tagihan sedang dibuat menerima `409 PAYMENT_IN_PROGRESS` dengan header `Retry-After: 2`, lalu cukup mengulang permintaan yang sama. `POST /api/orders/{id}/cancel` untuk order yang sudah dibatalkan dijawab 204. Rinciannya ada di `../system-design/03-hold-dan-konkurensi.md` dan `../system-design/04-pembayaran.md`.

## Banner dan denah event

Banner dan denah venue disimpan di bucket Supabase Storage yang privat (`event-banner` dan `event-denah`), dicatat di tabel `event_media` (migrasi 0006), lalu disajikan ulang dari origin sendiri lewat `GET /api/events/{id}/banner` dan `GET /api/events/{id}/venue-map`. Dengan begitu CSP `img-src` tidak perlu dilonggarkan dan browser tidak pernah menghubungi Supabase. Banner lama di tabel `event_banners` (migrasi 0004) tetap tampil sampai diunggah ulang. Aturan yang dipegang server:

- Body `PUT` berisi `{"data": "<base64>"}` tanpa awalan `data:`. Jenis berkas dikenali dari isi (`http.DetectContentType` lalu `image.DecodeConfig`), bukan dari nama berkas atau header klien. Hanya JPEG dan PNG yang diterima, sehingga SVG yang bisa berisi script selalu ditolak. Dimensi dibaca dari header sebelum gambar didekode penuh, lalu gambar disimpan ulang oleh server sehingga metadata EXIF ikut terbuang.
- **Banner**: maksimal 600 KB, minimal 1200x600 dan maksimal 4000x4000 piksel, rasio lebar banding tinggi 1,5 sampai 2,2 (16:10, 16:9, dan 2:1 masuk).
- **Denah**: maksimal 2 MB, sisi terpanjang 1000 sampai 4000 piksel, sisi terpendek minimal 400 piksel, rasio bebas. Denah harus memperlihatkan posisi panggung, nama setiap zona sesuai nama zona di ZTix, dan pintu masuk; frontend meminta penyelenggara mencentang ketiganya sebelum menyimpan.
- Hanya pemilik event yang bisa mengganti atau menghapus gambar. Event milik orang lain dijawab 404. Objek lama di bucket dihapus setelah gambar baru tercatat.
- Event berisi `imageUrl` (`/api/events/{id}/banner?v=<waktu ubah>`) dan `venueMapUrl` (`/api/events/{id}/venue-map?v=<waktu ubah>`). Karena alamatnya berubah setiap kali gambar diganti, gambar event tayang dikirim dengan `Cache-Control: public, max-age=31536000, immutable`. Gambar event yang belum tayang hanya bisa dilihat pemiliknya dan dikirim dengan `private, no-store`.
- Bila bucket belum dikonfigurasi atau tidak bisa dihubungi, endpoint gambar menjawab `503 STORAGE_UNAVAILABLE`. Penjualan tiket tidak terpengaruh.

Frontend memotong banner di tengah bila rasionya di luar batas, lalu memperkecilnya ke lebar 1600 piksel dalam format JPEG. Denah tidak dipotong; sisi terpanjangnya diperkecil ke 3000 piksel dan PNG tetap PNG agar tulisan zona tajam. Event juga membawa `minPrice`, yaitu harga tiket termurah tanpa biaya layanan dari zona berdiri dan kelas kursi yang masih punya kursi bukan diblokir. Kartu event memakai banner dan harga ini bersama judul, lokasi, dan jam mulai dalam WIB.

Zona kursi membawa `stagePosition` (`TOP`, `BOTTOM`, `LEFT`, `RIGHT`, atau `NONE`, bawaan `TOP`) yang dipilih penyelenggara saat membuat zona. Peta kursi pembeli menggambar panggung di sisi tersebut. Panggung yang berada di dalam grid, misalnya panggung tengah atau catwalk, digambar dengan sel `S` di layout. Sel itu tidak menjadi kursi, dan backend mengirimnya kembali sebagai `stageAreas`, yaitu daftar persegi `{row, col, rows, cols}` (paling banyak 10 per zona).

## Kapasitas izin venue

`POST /api/organizer/events` wajib membawa `venueCapacity` (1 sampai 1.000.000 orang). Saat zona kursi atau zona berdiri ditambahkan, server menjumlahkan semua kursi (termasuk yang diblokir) dengan kuota zona berdiri. Zona yang membuat totalnya melebihi kapasitas ditolak `400 INVALID_INPUT` dengan pesan yang menyebut sisa kapasitas. `GET /api/organizer/events/{id}` mengirim `venueCapacity` dan `capacityUsed` agar halaman penyelenggara bisa menampilkan sisa kapasitas. Event yang dibuat sebelum migrasi 0007 bernilai `venueCapacity: null` dan tidak dibatasi.

### Akun petugas

Event Partner bisa membuat akun petugas sendiri, sehingga tidak perlu meminta admin. Aturan yang dipegang server:

- Role akun selalu `CHECKIN_STAFF`. Body hanya menerima `name`, `email`, dan `password`, sehingga field `role` atau `verified` ditolak 400.
- Password minimal 10 karakter, di-hash dengan PBKDF2 yang sama dengan registrasi, dan tidak pernah dikembalikan atau dicatat di log.
- Email yang sudah terdaftar dijawab 409 `EMAIL_TAKEN`. Untuk akun petugas yang sudah ada, gunakan `POST /api/organizer/events/{id}/staff` dengan email-nya.
- Akun, penugasan, dan audit log `staff.create` disimpan dalam satu transaksi, lalu pembuatnya dicatat di `users.created_by`.
- Mencabut akses (`DELETE .../staff/{userId}`) hanya menghapus penugasan. Bila petugas tidak lagi ditugaskan di event mana pun, semua session-nya dihapus agar perangkat di pintu masuk langsung keluar. Pemindai lalu mengarahkan petugas ke halaman login.

Catatan: akun petugas yang sudah ada bisa ditugaskan oleh Event Partner mana pun yang mengetahui email-nya, sama seperti sebelum fitur ini dibuat. Akun itu tetap hanya bisa memindai tiket event yang ditugaskan kepadanya.

### Monitoring check-in

`POST /api/checkin` mencatat setiap pindaian ke `checkin_logs`, termasuk yang ditolak, dalam transaksi yang sama dengan update tiket. `GET /api/organizer/events/{id}/checkins` mengembalikan `totalTickets` (tiket ACTIVE ditambah USED), `checkedIn` (tiket USED), dan 200 pindaian terbaru. Untuk `NOT_FOUND` dan `WRONG_EVENT`, zona, kursi, dan kode order tidak dikirim, dan token QR tidak pernah disimpan atau dikirim. Skema tabelnya ada di [`../database/schema.md`](../database/schema.md).

### ID yang rusak

Endpoint di kelompok ini memeriksa bentuk UUID sebelum ke database. ID path atau `eventId` yang bukan UUID dijawab 404, dan `eventId` rusak di `POST /api/checkin` dijawab 403 seperti event yang tidak ditugaskan. Endpoint lama belum memakai pemeriksaan ini, sehingga ID rusak di sana masih bisa dijawab 500.

## Alur pembelian dari sisi API

Urutan panggilan untuk satu pembelian kursi, sama dengan sequence diagram UC-07 pada laporan:

1. `GET /api/events/{id}` untuk menampilkan zona.
2. `GET /api/zones/{zoneId}/seats` untuk peta kursi.
3. `POST /api/orders` dengan `seatIds`. Respons 201 berisi `holdExpiresAt` dan `serverTime` untuk hitung mundur. Respons 409 `SEAT_UNAVAILABLE` berarti kembali ke langkah 2.
4. `POST /api/orders/{id}/checkout` dengan data pemesan dan metode bayar. Respons berisi nomor VA atau QRIS.
5. `GET /api/orders/{id}` tiap 5 detik sampai status berubah dari `AWAITING_PAYMENT`.
6. Bila `PAID`, `GET /api/me/tickets` untuk menampilkan QR.

## Perubahan kontrak

Selama versi masih 0.x, kontrak boleh berubah tanpa versi path baru, karena frontend dan backend dirilis bersama dalam satu binary. Setiap perubahan tetap harus memperbarui `openapi.yaml`, `types.ts`, dan tabel di dokumen ini. Kalau suatu saat ada klien lain di luar frontend ZTix (misalnya aplikasi mobile), endpoint mulai diberi versi di path (`/api/v1/...`) dan perubahan yang tidak kompatibel hanya masuk ke versi baru.
