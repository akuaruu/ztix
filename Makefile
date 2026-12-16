# ZTix: perintah pengembangan. Jalankan dari root repo.
# Target backend membaca konfigurasi dari backend/.env. File .env di root repo
# khusus frontend dan tidak dibaca di sini.
#
# Resep sengaja tidak memakai sintaks khusus shell POSIX (rm, cp, VAR=x cmd), agar
# Makefile ini jalan di Linux/macOS (sh) maupun Windows (cmd.exe, misalnya GNU make
# dari `winget install ezwinports.make`). Operasi file ada di scripts/tasks.mjs.

-include backend/.env
export

ifeq ($(OS),Windows_NT)
EXE := .exe
endif

BIN := bin/ztix$(EXE)
# File ini ditulis ulang oleh npm setiap kali node_modules dipasang, jadi bisa
# dipakai sebagai penanda bahwa dependency frontend sudah sesuai lockfile.
NODE_MODULES := frontend/node_modules/.package-lock.json

.PHONY: help tidy web build test test-go test-web test-integration vet run seed migrate check-env dev-db dev-redis dev-web docker clean

help:
	$(info make tidy     unduh dependency Go dan buat go.sum (wajib sekali di awal))
	$(info make dev-db   jalankan PostgreSQL lewat docker compose)
	$(info make dev-redis jalankan Redis lewat docker compose (opsional, untuk cache))
	$(info make seed     isi data contoh (development saja))
	$(info make run      jalankan backend di :8080)
	$(info make dev-web  jalankan Vite dev server di :5173 (proxy /api ke :8080))
	$(info make test     test Go + typecheck frontend)
	$(info make test-integration  test integrasi dengan PostgreSQL embedded (lihat backend/test/integration/README.md))
	$(info make build    build frontend lalu binary monolith ke $(BIN))
	$(info make docker   build image Docker)
	$(info make clean    hapus hasil build)
	@cd .

tidy:
	cd backend && go mod tidy

$(NODE_MODULES): frontend/package.json frontend/package-lock.json
	cd frontend && npm ci

web: $(NODE_MODULES)
	cd frontend && npm run build
	node scripts/tasks.mjs sync-webui

build: export CGO_ENABLED := 0
build: web
	cd backend && go build -trimpath -ldflags="-s -w" -o ../$(BIN) ./cmd/ztix

vet:
	cd backend && go vet ./...

test: test-go test-web

test-go:
	cd backend && go test ./...

test-web: $(NODE_MODULES)
	cd frontend && npm run typecheck

# Modul Go terpisah. Tidak membaca DATABASE_URL; database diatur lewat
# ZTIX_TEST_DATABASE_URL atau PostgreSQL embedded bila kosong.
test-integration:
	cd backend/test/integration && go test -count=1 ./...

check-env:
	$(if $(DATABASE_URL),,$(error DATABASE_URL kosong. Salin backend/.env.example menjadi backend/.env lalu isi DATABASE_URL))

run: check-env
	cd backend && go run ./cmd/ztix serve

migrate: check-env
	cd backend && go run ./cmd/ztix migrate

seed: check-env
	cd backend && go run ./cmd/ztix seed

dev-db:
	docker compose up -d db

dev-redis:
	docker compose up -d redis

dev-web: $(NODE_MODULES)
	cd frontend && npm run dev

docker:
	docker build -t ztix:latest .

clean:
	node scripts/tasks.mjs clean
