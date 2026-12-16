# ZTix

**Platform tiket event dengan zona kursi bernomor dan zona berdiri dalam satu event.**

![Go](https://img.shields.io/badge/Go-1.24-00ADD8?logo=go&logoColor=white)
![React](https://img.shields.io/badge/React-18-61DAFB?logo=react&logoColor=black)
![TypeScript](https://img.shields.io/badge/TypeScript-5-3178C6?logo=typescript&logoColor=white)
![Vite](https://img.shields.io/badge/Vite-5-646CFF?logo=vite&logoColor=white)
![PostgreSQL](https://img.shields.io/badge/PostgreSQL-16-4169E1?logo=postgresql&logoColor=white)
![License](https://img.shields.io/badge/License-MIT-green)

ZTix memungkinkan penyelenggara menyusun layout zona kursi sendiri dalam bentuk grid seperti bioskop, dengan kelas Reguler dan VIP. Pembeli memilih kursi dari peta, lalu kursi ditahan selama 15 menit (dapat diatur 10–30 menit) sampai pembayaran diterima.

Proyek ini mengikuti rancangan laporan Rekayasa Perangkat Lunak (ST170). Dokumen akademik lama masih memakai nama proyek sebelumnya, **TiketZona**.

## Daftar isi

- [Fitur utama](#fitur-utama)
- [Teknologi](#teknologi)
- [Memulai](#memulai)
- [Mencoba aplikasi](#mencoba-aplikasi)
- [Perintah yang sering dipakai](#perintah-yang-sering-dipakai)
- [Pengujian](#pengujian)
- [Struktur proyek](#struktur-proyek)
- [Deployment](#deployment)
- [Dokumentasi](#dokumentasi)
- [Status dan batasan](#status-dan-batasan)
- [Lisensi](#lisensi)

## Fitur utama

- **Dua jenis zona dalam satu event.** Zona kursi bernomor dan zona berdiri berbasis kuota.
- **Editor layout grid.** Penyelenggara menyusun denah kursi Reguler dan VIP, memakai template, dan memblokir kursi tertentu.
- **Hold kursi dan kuota.** Kursi ditahan sekaligus lewat `UPDATE` bersyarat, lalu dilepas otomatis oleh `HoldExpiryJob` bila pembayaran tidak masuk.
- **Pembayaran lewat Xendit Payments API v3.** Mendukung QRIS, VA BCA, BNI, BRI, Mandiri, dan ShopeePay. Order lunas hanya melalui webhook yang terverifikasi.
- **E-ticket QR sekali pakai.** Dikirim lewat email (SMTP). Pengiriman WhatsApp masih berupa log.
- **Check-in petugas.** Kode yang sama ditolak dengan pesan "Sudah dipakai".
- **Panel admin.** Verifikasi penyelenggara dan review event sebelum tayang.

Logika hold dan kuota telah diuji langsung ke PostgreSQL 16 dengan 200 transaksi paralel (lihat `docs/system-design/03-hold-dan-konkurensi.md`).

## Teknologi

| Bagian | Teknologi |
| --- | --- |
| Backend | Go 1.24, standard library (`net/http`, `database/sql`, `log/slog`, `crypto/pbkdf2`), driver `pgx/v5` |
| Frontend | React 18, TypeScript 5, Vite 5, React Router 6 |
| Database | PostgreSQL 16 |
| Pembayaran | Xendit Payments API v3 (mode test untuk development) |
| Arsitektur | Monolith: frontend hasil build di-embed ke binary Go |

## Memulai

### Prasyarat

Go 1.24+, Node.js 20+ (disarankan 22 LTS), GNU make, dan Docker. Perintah instalasi untuk Windows, macOS, dan Linux ada di [docs/SETUP.md](docs/SETUP.md).

Di Windows, pasang make dengan `winget install ezwinports.make`, lalu buka terminal baru. Makefile dapat dijalankan dari PowerShell, cmd, maupun Git Bash.

### Menjalankan secara lokal

```bash
git clone https://github.com/akuaruu/ZTix.git
cd ZTix

cp backend/.env.example backend/.env   # konfigurasi backend
cp .env.example .env                   # konfigurasi frontend (hanya variabel VITE_)
```

Isi `backend/.env`:

- `DATABASE_URL`: connection string Supabase (mode *Session pooler*, port 5432), atau untuk PostgreSQL lokal dari Docker: `postgres://ztix:ztix-dev-only@localhost:5432/ztix?sslmode=disable`
- `XENDIT_SECRET_KEY`: key mode test (`xnd_development_...`)
- `XENDIT_WEBHOOK_TOKEN`: token verifikasi dari Dashboard Xendit

Lalu siapkan database dan jalankan backend:

```bash
make dev-db      # hanya bila memakai PostgreSQL lokal
make seed        # migrasi dan data contoh
make run         # backend di http://localhost:8080
```

Di terminal lain, jalankan frontend:

```bash
make dev-web     # http://localhost:5173
```

Buka http://localhost:5173. Vite meneruskan semua request `/api` ke backend, sehingga cookie sesi tetap berada di origin yang sama.

> **Catatan:** `make seed` hanya bisa dijalankan sekali pada database yang masih kosong. Panduan lengkap beserta pemecahan masalah ada di [docs/RUNNING.md](docs/RUNNING.md).

### Menjalankan dengan Docker

```bash
docker compose --profile app up --build
```

Aplikasi tersedia di http://localhost:8080. Server menjalankan migrasi otomatis saat start, tetapi data contoh tetap diisi dengan `make seed` dari host.

## Mencoba aplikasi

### Akun contoh

Semua akun dari `make seed` memakai password `ZTix-dev-12345`. Akun ini hanya untuk development.

| Email | Peran |
| --- | --- |
| `buyer@ztix.local` | Pembeli |
| `organizer@ztix.local` | Penyelenggara (sudah diverifikasi) |
| `staff@ztix.local` | Petugas check-in untuk event contoh |
| `admin@ztix.local` | Admin |
| `pending@ztix.local` | Penyelenggara yang belum diverifikasi |

Seed membuat event **Konser Demo ZTix** yang sudah tayang, dengan zona kursi "Tribun A" (5 baris × 10 kursi, dua baris depan VIP) dan zona berdiri "Festival" berkapasitas 200. Event **Seminar Demo ZTix** dibuat dalam status menunggu review admin. ID event tercetak di log seed.

### Alur pembelian sampai check-in

1. Masuk sebagai `buyer@ztix.local`, buka event contoh, pilih kursi di Tribun A, lalu tekan **Pesan**.
2. Isi data pemesan, pilih metode bayar, lalu tekan **Bayar**.
3. Lunasi pembayaran lewat simulasi di Dashboard Xendit mode test. Webhook harus bisa mencapai laptopmu lewat tunnel HTTPS (lihat `docs/system-design/04-pembayaran.md`). Setelah webhook diterima, halaman berpindah ke status berhasil.
4. Buka **Tiket Saya**. Pada mode development, ID event dan kode tiket ditampilkan di bawah QR.
5. Keluar, masuk sebagai `staff@ztix.local`, buka **Check-in**, lalu tempel ID event dan kode tiket. Validasi kode yang sama dua kali untuk melihat penolakan "Sudah dipakai" (AC-04).

Untuk melihat rebutan kursi, buka event yang sama di dua browser dengan dua akun pembeli berbeda, pilih kursi yang sama, lalu tekan **Pesan** hampir bersamaan.

### Sisi penyelenggara dan admin

- **Penyelenggara** (`organizer@ztix.local`): dashboard menampilkan kedua event contoh. Halaman detail event berisi editor layout grid, template "Auditorium Demo 5x10", zona berdiri, blokir kursi, dan penugasan petugas.
- **Admin** (`admin@ztix.local`): verifikasi `pending@ztix.local`, lalu setujui "Seminar Demo ZTix".

## Perintah yang sering dipakai

| Perintah | Fungsi |
| --- | --- |
| `make dev-db` | Menjalankan PostgreSQL lokal lewat Docker Compose |
| `make seed` | Migrasi dan data contoh (ditolak bila `APP_ENV=production`) |
| `make run` | Menjalankan backend di :8080 |
| `make dev-web` | Menjalankan Vite dev server di :5173 |
| `make test` | Test Go dan typecheck frontend |
| `make build` | Build frontend lalu satu binary di `bin/ztix` (`bin/ztix.exe` di Windows) |
| `make docker` | Membuat image Docker `ztix:latest` |
| `make help` | Menampilkan semua perintah |

Daftar lengkap, cara menjalankan tanpa make, dan tabel konfigurasi ada di [docs/RUNNING.md](docs/RUNNING.md).

## Pengujian

```bash
make test
```

Test Go tidak membutuhkan database maupun koneksi ke Xendit, karena memakai test double di memori dan server Xendit tiruan (`httptest`). `TestOpenAPIMatchesRoutes` memastikan setiap route di kode tercatat di `docs/api/openapi.yaml`.

## Struktur proyek

```text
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
│       ├── auth/              password dan session
│       ├── notification/      email dan WhatsApp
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
├── docs/                      PRD, API contract, skema database, system design
├── scripts/tasks.mjs          operasi file lintas platform untuk Makefile
├── docker-compose.yml
└── Makefile
```

## Deployment

Backend dan frontend memiliki konfigurasi terpisah sehingga dapat di-deploy sendiri-sendiri. Backend hanya membaca `backend/.env` (atau environment variable), sedangkan `.env` di root khusus frontend dan hanya boleh berisi variabel `VITE_` yang tidak rahasia. Kedua file sudah tercantum di `.gitignore`.

Image Docker memakai `distroless` dan berjalan sebagai user non-root. Dengan `APP_ENV=production`, backend mewajibkan:

- key Xendit live,
- cookie aman,
- `PUBLIC_BASE_URL` berskema HTTPS.

Aturan konfigurasi produksi lengkap ada di `docs/system-design/06-operasional.md`, dan daftar yang wajib selesai sebelum rilis ada di `docs/system-design/05-standar-keamanan.md`. Endpoint `GET /healthz` dapat dipakai sebagai health check.

## Dokumentasi

| Dokumen | Isi |
| --- | --- |
| [docs/SETUP.md](docs/SETUP.md) | Instalasi lingkungan pengembangan |
| [docs/RUNNING.md](docs/RUNNING.md) | Menjalankan, menguji, dan membangun proyek |
| [docs/PRD.md](docs/PRD.md) | Kebutuhan produk, MVP, desain, rencana rilis |
| [docs/PROJECT_CONTEXT.md](docs/PROJECT_CONTEXT.md) | Konteks proyek secara keseluruhan |
| [docs/api/openapi.yaml](docs/api/openapi.yaml) | API contract (OpenAPI 3.1) |
| [docs/system-design/](docs/system-design/) | Arsitektur, data, konkurensi, pembayaran, keamanan, operasional |
| [docs/traceability.md](docs/traceability.md) | Pemetaan FR/NFR ke kode, endpoint, halaman, dan test |

Skema database tersedia dalam format DBML (untuk dbdiagram.io) dan Mermaid di `docs/database/`.

## Status dan batasan

- **Image Docker** belum pernah dibangun dengan `docker build`. `go.sum` sudah ada dan backend sudah dikompilasi dengan Go 1.24 seperti di Dockerfile.
- **WhatsApp** masih berupa log. Email e-ticket terkirim lewat SMTP bila `SMTP_*` diisi. Penyedia WhatsApp (misalnya WhatsApp Business API) dipasang lewat interface `notification.Sender`.

## Lisensi

Dirilis di bawah lisensi MIT. Lihat berkas `LICENSE`.