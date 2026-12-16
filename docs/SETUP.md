# Panduan instalasi lingkungan pengembangan

Dokumen ini berisi perintah untuk memasang semua bahasa dan alat yang dibutuhkan ZTix, di Windows, macOS, maupun Linux. Setelah semua terpasang, bagian terakhir menjelaskan cara menjalankan proyek untuk pertama kali.

## Yang dibutuhkan

| Alat | Versi | Dipakai untuk |
| --- | --- | --- |
| Git | apa saja | mengambil dan mengelola kode |
| Go | 1.24 atau lebih baru | backend (`backend/`) |
| Node.js dan npm | 20 atau lebih baru (disarankan 22 LTS) | frontend (`frontend/`) |
| GNU make | 3.81 atau lebih baru | menjalankan perintah di `Makefile` |
| Docker dan Docker Compose | Docker Desktop atau Docker Engine terbaru | PostgreSQL 16 dan image aplikasi |

TypeScript, Vite, React, dan alat pemeriksa API contract tidak perlu dipasang secara global. Semuanya tercatat di `frontend/package.json` atau dijalankan lewat `npx`, sehingga versinya sama di setiap komputer. Penjelasannya ada di bagian [TypeScript dan Vite](#typescript-dan-vite) dan [API contract](#api-contract-openapiyaml).

ZTix tidak memakai Next.js. Frontend dibangun dengan React dan Vite, lalu hasil build-nya di-embed ke binary Go. Karena itu Next.js tidak perlu dipasang. Bila suatu saat tim memutuskan pindah ke Next.js, keputusan itu perlu dicatat lebih dulu di `docs/PRD.md` dan `docs/system-design/01-arsitektur.md`, karena cara frontend disajikan oleh backend akan ikut berubah.

## Windows 10 dan 11

Gunakan `winget`, yang sudah tersedia di Windows 10 (versi 1809 ke atas) dan Windows 11. Jalankan di PowerShell:

```powershell
winget install --id Git.Git -e
winget install --id GoLang.Go -e
winget install --id OpenJS.NodeJS.LTS -e
winget install --id ezwinports.make -e
winget install --id Docker.DockerDesktop -e
```

Setelah semua terpasang, tutup seluruh terminal dan seluruh jendela VS Code, lalu buka kembali. Terminal yang sudah terbuka sebelumnya tidak membaca PATH yang baru, sehingga perintah seperti `make` atau `go` akan dianggap tidak dikenal. Bila tidak ingin menutup VS Code, muat ulang PATH di terminal yang sedang dipakai:

```powershell
$env:Path = [Environment]::GetEnvironmentVariable('Path','Machine') + ';' + [Environment]::GetEnvironmentVariable('Path','User')
```

Docker Desktop di Windows membutuhkan WSL 2. Bila Docker Desktop meminta, jalankan perintah berikut di PowerShell sebagai Administrator, lalu restart komputer:

```powershell
wsl --install
```

Setelah itu buka Docker Desktop sekali dan tunggu sampai statusnya "Engine running". Perintah `docker` hanya bisa dipakai selama Docker Desktop berjalan.

`Makefile` ZTix bisa dijalankan dari PowerShell, cmd, maupun Git Bash, karena resepnya tidak memakai perintah khusus shell Linux.

## macOS

Pasang Homebrew lebih dulu bila belum ada:

```bash
/bin/bash -c "$(curl -fsSL https://raw.githubusercontent.com/Homebrew/install/HEAD/install.sh)"
```

Lalu pasang alatnya:

```bash
xcode-select --install          # menyediakan git dan make
brew install go node
brew install --cask docker      # Docker Desktop
```

Buka aplikasi Docker dari folder Applications sekali, lalu tunggu sampai ikon paus di menu bar berhenti bergerak. Perintah ini berlaku untuk Mac Intel maupun Apple Silicon.

## Linux

### Ubuntu dan Debian

Paket Go dan Node.js dari `apt` biasanya terlalu lama untuk ZTix, jadi keduanya dipasang dari sumber resminya.

```bash
sudo apt update
sudo apt install -y git make curl ca-certificates tar

# Go dari go.dev. Ganti GO_VERSION dengan rilis 1.24 atau yang lebih baru dari https://go.dev/dl
GO_VERSION=1.24.0
ARCH=$(dpkg --print-architecture)   # amd64 atau arm64
curl -fsSL "https://go.dev/dl/go${GO_VERSION}.linux-${ARCH}.tar.gz" -o /tmp/go.tar.gz
sudo rm -rf /usr/local/go && sudo tar -C /usr/local -xzf /tmp/go.tar.gz
echo 'export PATH=$PATH:/usr/local/go/bin:$HOME/go/bin' >> ~/.bashrc

# Node.js lewat nvm, tanpa sudo
curl -o- https://raw.githubusercontent.com/nvm-sh/nvm/v0.40.1/install.sh | bash
source ~/.bashrc
nvm install 22

# Docker Engine beserta plugin docker compose
curl -fsSL https://get.docker.com | sudo sh
sudo usermod -aG docker "$USER"
```

Keluar dari sesi login lalu masuk lagi (atau restart) agar PATH baru dan grup `docker` berlaku. Tanpa langkah ini, perintah `docker` harus selalu diawali `sudo`.

### Fedora

Fedora 42 ke atas sudah menyertakan Go 1.24. Di versi yang lebih lama, periksa `go version` setelah instalasi, dan bila masih di bawah 1.24, pasang Go dari tarball seperti pada bagian Ubuntu.

```bash
sudo dnf install -y git make golang nodejs npm
curl -fsSL https://get.docker.com | sudo sh
sudo systemctl enable --now docker
sudo usermod -aG docker "$USER"
```

Untuk distro lain, pasang Go dari https://go.dev/dl dan Node.js lewat nvm seperti pada bagian Ubuntu, lalu ikuti petunjuk Docker Engine untuk distro tersebut di https://docs.docker.com/engine/install/.

## Memeriksa hasil instalasi

Perintah berikut sama di semua sistem operasi. Setiap baris harus menampilkan nomor versi, bukan pesan "not recognized" atau "command not found".

```bash
git --version
go version             # go1.24 atau lebih baru
node --version         # v20 atau lebih baru
npm --version
make --version
docker --version
docker compose version
```

## TypeScript dan Vite

TypeScript, Vite, React, dan library frontend lain tercatat di `frontend/package.json` dan dikunci versinya di `frontend/package-lock.json`. Semuanya terpasang ke `frontend/node_modules` dengan satu perintah:

```bash
cd frontend
npm ci
```

`npm ci` memasang versi yang persis sama dengan lockfile, sehingga hasilnya identik di setiap laptop. Gunakan `npm install <nama-paket>` hanya bila memang sedang menambah dependency, lalu commit `package.json` dan `package-lock.json` bersama-sama.

Langkah ini juga dijalankan otomatis oleh `make test`, `make dev-web`, dan `make web` bila `node_modules` belum ada atau lockfile berubah. Karena memakai versi lokal proyek, jalankan TypeScript dan Vite lewat npm, bukan versi global:

```bash
npm run typecheck      # tsc dari node_modules
npm run dev            # Vite dev server di http://localhost:5173
npm run build          # build produksi ke frontend/dist
npx tsc --version      # melihat versi TypeScript yang dipakai proyek
```

## Dependency Go

Satu-satunya dependency eksternal backend adalah driver `pgx`. Versinya tercatat di `backend/go.mod` dan `backend/go.sum`, lalu diunduh otomatis saat pertama kali build atau test:

```bash
cd backend
go mod download
```

Jalankan `make tidy` hanya setelah menambah atau menghapus import dari luar standard library, lalu commit `go.mod` dan `go.sum` bersama-sama.

## API contract (openapi.yaml)

Kontrak API ada di `docs/api/openapi.yaml` dengan format OpenAPI 3.1. Tidak ada alat yang perlu dipasang permanen, karena kontrak ini diperiksa dengan tiga cara berikut.

Pertama, test Go `TestOpenAPIMatchesRoutes` memastikan setiap route di kode tercatat di kontrak. Test ini ikut berjalan di `make test`, sehingga hanya membutuhkan Go.

Kedua, kontrak bisa dibaca dalam tampilan yang rapi. Bisa dengan membuka https://editor.swagger.io lalu menempel isi `openapi.yaml`, atau dengan membuat halaman HTML statis (butuh Node.js):

```bash
npx @redocly/cli build-docs docs/api/openapi.yaml -o api-docs.html
```

Ketiga, struktur YAML-nya bisa diperiksa terhadap standar OpenAPI:

```bash
npx @redocly/cli lint docs/api/openapi.yaml
```

Dua perintah `npx` di atas mengunduh Redocly CLI sementara saat pertama kali dijalankan. Bila menyunting YAML di VS Code, ekstensi "YAML" dari Red Hat dan "OpenAPI (Swagger) Editor" dari 42Crunch membantu menandai kesalahan sejak mengetik.

## Menjalankan ZTix pertama kali

Setelah semua alat terpasang, jalankan dari root repo. Perintahnya sama di PowerShell, macOS, dan Linux.

```bash
cp backend/.env.example backend/.env   # konfigurasi backend (Supabase, Xendit), jangan di-commit
cp .env.example .env                   # konfigurasi frontend, hanya variabel VITE_
make test               # test Go dan typecheck frontend, tidak butuh database
make seed               # migrasi dan data contoh ke database di backend/.env
make run                # backend di http://localhost:8080
```

Di terminal kedua:

```bash
make dev-web            # frontend di http://localhost:5173
```

Buka http://localhost:5173. Akun contoh dan alur pembelian yang bisa dicoba ada di `README.md`.

Untuk menjalankan semuanya di dalam container tanpa memasang Go dan Node.js di komputer, cukup Docker yang dibutuhkan:

```bash
docker compose --profile app up --build
```

Aplikasi akan tersedia di http://localhost:8080.

## Masalah yang sering muncul

| Gejala | Penyebab dan solusi |
| --- | --- |
| `make`, `go`, atau `node` tidak dikenali padahal sudah dipasang | Terminal dibuka sebelum instalasi. Tutup semua terminal dan VS Code lalu buka lagi, atau muat ulang PATH seperti di bagian Windows. |
| `make run` berhenti dengan pesan `DATABASE_URL kosong` | File `backend/.env` belum dibuat. Jalankan `cp backend/.env.example backend/.env` lalu isi `DATABASE_URL`. |
| Backend gagal dengan `dial error` ke `localhost:5432` padahal memakai Supabase | Terminal sudah punya `DATABASE_URL` lama, yang selalu menang atas `backend/.env`. Periksa `$env:DATABASE_URL`, hapus dengan `Remove-Item Env:DATABASE_URL`, dan pastikan `.env` di root tidak berisi variabel backend. |
| `docker` gagal dengan `permission denied` di Linux | Pengguna belum masuk grup `docker`. Jalankan `sudo usermod -aG docker "$USER"`, lalu logout dan login lagi. |
| Port 5432 atau 8080 sudah dipakai | Ada PostgreSQL atau aplikasi lain yang berjalan di port itu. Matikan aplikasi tersebut, atau ubah port di `.env` dan `docker-compose.yml`. |
| `npm ci` gagal karena lockfile tidak cocok | `package.json` diubah tanpa memperbarui lockfile. Jalankan `npm install` di `frontend/`, lalu commit kedua file. |
