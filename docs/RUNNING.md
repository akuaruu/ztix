# Panduan menjalankan ZTix

Dokumen ini menjelaskan cara menjalankan database, backend, dan frontend ZTix selama pengembangan, beserta cara menjalankan test, membuat build, dan memakai Docker. Semua alat yang dibutuhkan (Go, Node.js, make, Docker) harus sudah terpasang. Cara memasangnya ada di [SETUP.md](SETUP.md).

Semua perintah dijalankan dari root repo, kecuali bila disebutkan lain. Perintah `make` sama di PowerShell, cmd, Git Bash, macOS, dan Linux.

## Gambaran singkat

Selama pengembangan, ZTix berjalan sebagai tiga proses:

| Proses | Perintah | Alamat |
| --- | --- | --- |
| PostgreSQL 16 (di Docker) | `make dev-db` | `localhost:5432` |
| Backend Go | `make run` | http://localhost:8080 |
| Frontend Vite | `make dev-web` | http://localhost:5173 |

Buka aplikasi lewat http://localhost:5173. Vite meneruskan setiap request `/api` ke backend di port 8080, sehingga cookie session tetap berada di origin yang sama. Perubahan pada kode frontend langsung terlihat di browser tanpa perlu restart.

## Pertama kali

Langkah ini cukup dilakukan sekali di setiap laptop.

```bash
cp backend/.env.example backend/.env   # konfigurasi backend
cp .env.example .env                   # konfigurasi frontend
```

Backend dan frontend punya file konfigurasi sendiri karena nanti di-deploy terpisah. Backend hanya membaca `backend/.env`, sedangkan `.env` di root repo khusus frontend (Vite) dan hanya boleh berisi variabel `VITE_` yang tidak rahasia. Kedua file sudah tercantum di `.gitignore`, jadi jangan di-commit.

Isi `DATABASE_URL` di `backend/.env` dengan connection string Supabase mode *Session pooler* (port 5432), serta `XENDIT_SECRET_KEY` mode test dan `XENDIT_WEBHOOK_TOKEN`. Bila memakai PostgreSQL lokal dari `make dev-db`, isi `DATABASE_URL` dengan `postgres://ztix:ztix-dev-only@localhost:5432/ztix?sslmode=disable`.

Variabel yang sudah ada di environment terminal selalu menang atas isi `backend/.env`. Bila backend tiba-tiba menyambung ke database yang salah, periksa `$env:DATABASE_URL` di PowerShell, karena beberapa ekstensi VS Code memuat `.env` ke terminal secara otomatis.

Pastikan Docker Desktop sudah berjalan (di Linux, layanan `docker`), lalu nyalakan database dan isi data contoh:

```bash
make dev-db
make seed
```

`make seed` menjalankan migrasi lalu membuat akun dan event contoh. Seed hanya bisa dijalankan sekali pada database yang masih kosong, karena email akun contoh tidak boleh dobel. Untuk mengulang dari awal, lihat bagian [Mengosongkan database](#mengosongkan-database).

## Menjalankan sehari-hari

Buka dua terminal.

Terminal pertama, untuk backend:

```bash
make dev-db      # aman diulang, tidak berbuat apa-apa bila database sudah jalan
make run
```

Terminal kedua, untuk frontend:

```bash
make dev-web
```

Pada pemakaian pertama, `make dev-web` menjalankan `npm ci` lebih dulu untuk memasang dependency frontend. Setelah itu buka http://localhost:5173.

Backend tidak memuat ulang dirinya sendiri saat kode Go berubah. Setelah mengubah file di `backend/`, hentikan `make run` dengan `Ctrl+C` lalu jalankan lagi. Migrasi database dijalankan otomatis setiap kali backend start.

Untuk menghentikan semuanya, tekan `Ctrl+C` di kedua terminal, lalu matikan database bila perlu:

```bash
docker compose stop db
```

## Akun contoh

Semua akun dari `make seed` memakai password `ZTix-dev-12345`.

| Email | Role |
| --- | --- |
| `buyer@ztix.local` | Pembeli |
| `organizer@ztix.local` | Penyelenggara (sudah diverifikasi) |
| `staff@ztix.local` | Petugas check-in untuk event contoh |
| `admin@ztix.local` | Admin |
| `pending@ztix.local` | Penyelenggara yang belum diverifikasi |

Langkah mencoba alur pembelian sampai check-in ada di `README.md`, bagian "Mencoba alur pembelian".

## Daftar perintah make

| Perintah | Fungsi |
| --- | --- |
| `make help` | menampilkan daftar perintah |
| `make dev-db` | menjalankan PostgreSQL lewat docker compose |
| `make migrate` | hanya menjalankan migrasi database |
| `make seed` | migrasi lalu mengisi data contoh (ditolak bila `APP_ENV=production`) |
| `make run` | menjalankan backend di :8080 |
| `make dev-web` | menjalankan Vite dev server di :5173 |
| `make test` | test Go dan typecheck frontend |
| `make test-go` | hanya test Go |
| `make test-web` | hanya typecheck frontend |
| `make vet` | pemeriksaan statis `go vet` |
| `make web` | build frontend lalu menyalinnya ke folder embed backend |
| `make build` | build frontend lalu satu binary monolith ke `bin/ztix` (`bin/ztix.exe` di Windows) |
| `make docker` | build image Docker `ztix:latest` |
| `make tidy` | merapikan `go.mod` dan `go.sum` setelah dependency Go berubah |
| `make clean` | menghapus hasil build dan mengembalikan placeholder frontend |

`make run`, `make seed`, dan `make migrate` membaca `backend/.env`. Bila file itu belum ada, ketiganya berhenti dengan pesan `DATABASE_URL kosong`.

## Test

```bash
make test
```

Test Go tidak membutuhkan database maupun koneksi ke Xendit karena memakai test double di memori dan server Xendit tiruan, sehingga bisa dijalankan tanpa Docker. Di dalamnya ada `TestOpenAPIMatchesRoutes`, yang gagal bila ada route di kode yang belum tercatat di `docs/api/openapi.yaml`.

Untuk menjalankan test satu paket atau satu fungsi saja:

```bash
cd backend
go test ./internal/order/...
go test ./internal/httpapi -run TestOpenAPIMatchesRoutes -v
```

## Build satu binary

```bash
make build
```

Perintah ini membuat build produksi frontend, menyalinnya ke `backend/internal/webui/dist`, lalu meng-compile backend menjadi satu file. Binary ini sudah berisi frontend, sehingga cukup dijalankan sendiri dan dibuka di http://localhost:8080. Binary tetap membaca konfigurasi dari environment variable, bukan dari `.env`. Jadi variabelnya perlu diisi dulu, seperti di bagian [Tanpa make](#tanpa-make).

```bash
./bin/ztix serve          # macOS dan Linux
.\bin\ztix.exe serve      # Windows
```

## Docker

Untuk menjalankan backend dan database sekaligus di dalam container, tanpa Go dan Node.js di komputer:

```bash
docker compose --profile app up --build
```

Aplikasi tersedia di http://localhost:8080, dengan frontend hasil build yang sudah di-embed. Database tetap terbuka di `localhost:5432`, sehingga data contoh bisa diisi dari host dengan `make seed` (butuh Go). Hentikan dengan `Ctrl+C`, atau jalankan di background dengan menambahkan `-d` lalu hentikan dengan `docker compose --profile app down`.

Untuk hanya membuat image-nya:

```bash
make docker
```

Image ini memakai `distroless`, tanpa shell, dan berjalan sebagai user non-root. Di production, image ini membutuhkan konfigurasi yang benar lewat environment variable. Aturannya ada di `docs/system-design/06-operasional.md`.

## Mengosongkan database

Perintah berikut menghapus container beserta volume datanya, lalu membuat ulang database yang masih kosong. Semua data lokal akan hilang.

```bash
docker compose down -v
make dev-db
make seed
```

Untuk masuk ke database lewat `psql` di dalam container:

```bash
docker compose exec db psql -U ztix -d ztix
```

## Tanpa make

Bila make belum terpasang, setiap target bisa diganti dengan perintah langsung. Backend tetap membaca `backend/.env` sendiri selama dijalankan dari folder `backend`, jadi tidak perlu mengisi variabel di terminal.

| Pengganti untuk | Perintah |
| --- | --- |
| `make dev-db` | `docker compose up -d db` |
| `make seed` | `cd backend && go run ./cmd/ztix seed` |
| `make run` | `cd backend && go run ./cmd/ztix serve` |
| `make dev-web` | `cd frontend && npm ci && npm run dev` |
| `make test` | `cd backend && go test ./...`, lalu `cd frontend && npm run typecheck` |

Di Windows PowerShell 5.1, `&&` tidak tersedia. Jalankan perintahnya satu per satu, misalnya `cd backend` lalu `go run ./cmd/ztix serve`.

## Konfigurasi

Semua konfigurasi backend dibaca dari environment variable atau `backend/.env`. Daftar lengkapnya ada di `backend/.env.example`. Yang paling sering perlu disentuh:

| Variabel | Bawaan | Keterangan |
| --- | --- | --- |
| `DATABASE_URL` | (wajib) | koneksi PostgreSQL |
| `HTTP_ADDR` | `:8080` | alamat backend. Bila diubah, sesuaikan juga `proxy` di `frontend/vite.config.ts` |
| `APP_ENV` | `development` | `production` mewajibkan key Xendit live, cookie aman, dan `PUBLIC_BASE_URL` HTTPS |
| `XENDIT_SECRET_KEY` | (wajib) | key mode test (`xnd_development_...`) untuk development |
| `XENDIT_WEBHOOK_TOKEN` | (wajib) | token verifikasi webhook dari Dashboard Xendit |
| `SERVICE_FEE_FLAT` | `5000` | biaya layanan per tiket, dalam rupiah |
| `HOLD_SWEEP_INTERVAL` | `30s` | jeda pembersihan hold yang habis, maksimal `60s` (NFR-03) |
| `SMTP_HOST`, `SMTP_PORT`, `SMTP_USERNAME`, `SMTP_PASSWORD`, `SMTP_FROM` | kosong, port `587` | pengiriman email e-ticket. Kosongkan `SMTP_HOST` agar email hanya dicatat ke log. Untuk mencoba di lokal, jalankan Mailpit lalu isi `SMTP_HOST=localhost` dan `SMTP_PORT=1025` |
| `REDIS_URL` | kosong | cache dan rate limit bersama. Untuk mencoba di lokal, jalankan `make dev-redis` lalu isi `redis://:ztix-dev-only@localhost:6379/0`. Kosong berarti semua baca langsung ke database |
| `WHATSAPP_PHONE_NUMBER_ID`, `WHATSAPP_ACCESS_TOKEN`, `WHATSAPP_TEMPLATE`, `WHATSAPP_TEMPLATE_LANG` | kosong, `ztix_eticket`, `id` | pengiriman e-ticket lewat WhatsApp Cloud API. Template harus disetujui Meta dulu (lihat `docs/system-design/06-operasional.md`). Kosong berarti pesan WhatsApp hanya dicatat ke log |
| `EVENT_FINISH_AFTER` | `24h` | event tayang otomatis menjadi Selesai setelah waktu mulai ditambah durasi ini |

Tidak ada gateway palsu. Pembayaran di development memakai mode test Xendit dan dilunasi lewat simulasi di Dashboard Xendit. Langkahnya, termasuk cara menerima webhook di localhost lewat tunnel HTTPS, ada di `docs/system-design/04-pembayaran.md` bagian "Menguji pembayaran di development".

Untuk memastikan backend hidup, buka http://localhost:8080/healthz. Responsnya `{"status":"ok"}`.

## Masalah yang sering muncul

| Gejala | Penyebab dan solusi |
| --- | --- |
| `make` tidak dikenali | Terminal dibuka sebelum make dipasang. Tutup semua terminal dan VS Code lalu buka lagi. Lihat [SETUP.md](SETUP.md). |
| `DATABASE_URL kosong` | `backend/.env` belum ada. Jalankan `cp backend/.env.example backend/.env` lalu isi `DATABASE_URL`. |
| `dial error` atau `connection refused` saat `make run` | Database belum berjalan. Nyalakan Docker Desktop, lalu `make dev-db`. |
| `make dev-db` gagal dengan pesan Docker tidak terhubung | Docker Desktop belum dibuka atau belum selesai start. |
| `make seed` gagal karena data sudah ada | Seed sudah pernah dijalankan. Kosongkan database terlebih dulu. |
| `address already in use` di port 8080, 5173, atau 5432 | Ada proses lain di port itu, mungkin `make run` atau `make dev-web` yang masih jalan di terminal lain. Hentikan proses tersebut. |
| Halaman di :8080 bertuliskan "Frontend belum di-build" | Wajar saat memakai `make run`. Buka :5173 untuk development, atau jalankan `make build` untuk binary yang sudah berisi frontend. |
| Frontend menampilkan error jaringan untuk setiap request | Backend belum berjalan. Jalankan `make run` di terminal lain. |
