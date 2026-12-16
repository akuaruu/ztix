# ZTix

ZTix adalah platform penjualan tiket event yang mendukung dua jenis zona dalam satu event, yaitu zona kursi bernomor dan zona berdiri. Penyelenggara menyusun layout zona kursi sendiri dalam bentuk grid seperti bioskop, dengan kelas Reguler dan VIP. Pembeli memilih kursi dari peta, lalu kursi ditahan selama 15 menit (bisa diatur 10–30 menit) sampai pembayaran diterima.

Repo ini adalah boilerplate monolith yang mengikuti rancangan pada laporan UTS Rekayasa Perangkat Lunak (ST170). Laporan tersebut masih memakai nama lama proyek, TiketZona.

## Teknologi

| Bagian | Teknologi |
| --- | --- |
| Backend | Go 1.24, standard library (`net/http`, `database/sql`, `log/slog`, `crypto/pbkdf2`), driver `pgx/v5` |
| Frontend | React 18, TypeScript 5, Vite 5, React Router 6 |
| Database | PostgreSQL 16 |
| Pembayaran | Xendit Payments API v3 (QRIS, VA BCA, BNI, BRI, Mandiri, ShopeePay). Development memakai mode test Xendit |

## Struktur folder

```
ztix/
├── backend/
│   ├── cmd/ztix/              entry point: serve, migrate, seed
│   └── internal/
│       ├── domain/            entity, enum, error domain
│       ├── order/             OrderService (UC-07, SEQ-xx)
│       ├── inventory/         SeatInventory dan QuotaInventory
│       ├── payment/           PaymentService, klien Xendit
│       ├── ticket/            e-ticket dan check-in
│       ├── event/             event, zona, layout grid, template
│       ├── admin/             antrean kerja admin (hanya baca)
│       ├── auth/              password, session
│       ├── notification/      email dan WhatsApp (masih log)
│       ├── job/               HoldExpiryJob
│       ├── httpapi/           router, handler, middleware keamanan
│       ├── store/postgres/    repository dan migrasi SQL
│       ├── webui/             frontend yang di-embed
│       └── app/               perakitan dependency dan seed
├── frontend/src/
│   ├── api/                   client dan tipe data API
│   ├── components/            SeatMap, Countdown, LayoutEditor
│   ├── pages/                 halaman pembeli, petugas, penyelenggara, admin
│   └── styles/                token desain dan CSS
├── docs/
│   ├── PRD.md                 kebutuhan produk, MVP, desain (font, warna), rencana rilis
│   ├── PROJECT_CONTEXT.md     konteks proyek secara keseluruhan
│   ├── api/                   API contract (OpenAPI 3.1) dan dokumentasinya
│   ├── database/              skema database (DBML untuk dbdiagram.io, Mermaid)
│   ├── system-design/         arsitektur, data, konkurensi, pembayaran, keamanan, operasional
│   └── traceability.md        FR/NFR ke kode, endpoint, halaman, dan test
└── .claude/skills/            caveman, ztix-frontend-design
```

## Menjalankan di komputer sendiri

Prasyarat: Go 1.24 atau lebih baru, Node.js 20 atau lebih baru, GNU make, dan Docker (untuk PostgreSQL). Perintah instalasinya untuk Windows, macOS, dan Linux ada di [docs/SETUP.md](docs/SETUP.md), sedangkan panduan lengkap menjalankan backend, frontend, test, build, dan Docker ada di [docs/RUNNING.md](docs/RUNNING.md).

Di Windows, pasang make dengan `winget install ezwinports.make`, lalu buka terminal baru. Makefile ini sengaja tidak memakai perintah khusus shell POSIX, sehingga bisa dijalankan dari PowerShell, cmd, maupun Git Bash. Operasi file seperti menyalin hasil build frontend dikerjakan oleh `scripts/tasks.mjs`.

```bash
cp backend/.env.example backend/.env   # konfigurasi backend: DATABASE_URL Supabase, key Xendit
cp .env.example .env                   # konfigurasi frontend (hanya variabel VITE_)
make seed        # migrasi + data contoh
make run         # backend di http://localhost:8080
```

Di terminal lain:

```bash
make dev-web     # http://localhost:5173, menjalankan npm ci dulu bila node_modules belum ada
```

Buka http://localhost:5173. Vite meneruskan semua request `/api` ke backend.

Untuk menjalankan semuanya dalam container: `docker compose --profile app up --build`, lalu buka http://localhost:8080. Server menjalankan migrasi otomatis saat start, tetapi data contoh tetap perlu diisi dengan `make seed` dari host.

`make build` menghasilkan satu binary di `bin/ztix` (`bin/ztix.exe` di Windows) yang sudah berisi frontend.

### Akun contoh

Semua akun dari `make seed` memakai password `ZTix-dev-12345`.

| Email | Role |
| --- | --- |
| `buyer@ztix.local` | Pembeli |
| `organizer@ztix.local` | Penyelenggara (sudah diverifikasi) |
| `staff@ztix.local` | Petugas check-in untuk event contoh |
| `admin@ztix.local` | Admin |
| `pending@ztix.local` | Penyelenggara yang belum diverifikasi, untuk mencoba halaman admin |

Seed membuat event "Konser Demo ZTix" yang sudah tayang, dengan zona kursi "Tribun A" (5 baris × 10 kursi, dua baris depan VIP) dan zona berdiri "Festival" berkapasitas 200. Seed juga membuat event "Seminar Demo ZTix" yang menunggu review admin. ID event tercetak di log seed.

### Mencoba alur pembelian

1. Masuk sebagai `buyer@ztix.local`, buka event contoh, pilih Tribun A, pilih beberapa kursi, lalu tekan Pesan.
2. Isi data pemesan, pilih metode bayar, lalu tekan Bayar.
3. Lunasi pembayaran lewat simulasi di Dashboard Xendit mode test. Webhook harus bisa mencapai laptopmu lewat tunnel HTTPS (lihat `docs/system-design/04-pembayaran.md`). Setelah webhook diterima, halaman berpindah sendiri ke status berhasil.
4. Buka Tiket Saya. Dalam mode development, ID event dan kode tiket ditampilkan di bawah QR.
5. Keluar, masuk sebagai `staff@ztix.local`, buka Check-in, lalu tempel ID event dan kode tiket. Coba validasi kode yang sama dua kali untuk melihat penolakan "Sudah dipakai" (AC-04).

Untuk melihat rebutan kursi, buka event yang sama di dua browser dengan dua akun pembeli berbeda, pilih kursi yang sama, lalu tekan Pesan hampir bersamaan.

Untuk mencoba sisi penyelenggara, masuk sebagai `organizer@ztix.local`. Dashboard menampilkan kedua event contoh, dan halaman detail event berisi editor layout grid, pilihan template "Auditorium Demo 5x10", zona berdiri, blokir kursi, dan penugasan petugas. Untuk sisi admin, masuk sebagai `admin@ztix.local`, lalu verifikasi `pending@ztix.local` dan setujui "Seminar Demo ZTix".

## Test

```bash
make test        # go test ./... dan typecheck frontend
```

Test Go tidak butuh database dan tidak memanggil Xendit, karena memakai test double di memori dan server Xendit tiruan (`httptest`). Test `TestOpenAPIMatchesRoutes` juga memastikan setiap route di kode tercatat di `docs/api/openapi.yaml`. Logika SQL untuk hold dan kuota sudah diuji langsung ke PostgreSQL 16 dengan 200 transaksi paralel, dan hasilnya dicatat di `docs/system-design/03-hold-dan-konkurensi.md`.

## Batasan yang perlu diketahui

- **Image Docker belum pernah di-build langsung.** `go.sum` sudah ada dan backend sudah dikompilasi dengan Go 1.24 seperti di Dockerfile, tetapi `docker build` sendiri belum dijalankan.
- **Xendit baru diuji sampai pembuatan transaksi.** Payload keenam metode bayar sudah diterima mode test Xendit. Alur webhook ujung ke ujung dan ShopeePay di ponsel belum diuji.
- **WhatsApp masih berupa log.** Email e-ticket sudah terkirim lewat SMTP bila `SMTP_*` di `backend/.env` diisi (tanpa itu email juga hanya dicatat ke log). Penyedia WhatsApp, misalnya WhatsApp Business API, dipasang lewat interface `notification.Sender`.
- **Halaman penyelenggara dan admin masih kerangka.** Alurnya sudah tersambung ke API, tetapi tampilan dan validasi di sisi form masih minimal. Admin belum bisa menandai refund selesai.

Daftar lengkap yang wajib diselesaikan sebelum produksi ada di `docs/system-design/05-standar-keamanan.md`.
