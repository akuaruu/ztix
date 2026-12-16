// Command ztix menjalankan monolith ZTix.
//
//	ztix          menjalankan server (migrasi otomatis saat start)
//	ztix migrate  hanya menjalankan migrasi
//	ztix seed     mengisi data contoh (development saja)
package main

import (
	"context"
	"database/sql"
	"log/slog"
	"os"
	"os/signal"
	"syscall"
	"time"

	_ "github.com/jackc/pgx/v5/stdlib" // driver PostgreSQL, satu-satunya dependency eksternal

	"ztix/internal/app"
	"ztix/internal/config"
	"ztix/internal/store/postgres"
)

func main() {
	log := slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelInfo}))
	cfg, err := config.Load()
	if err != nil {
		log.Error("konfigurasi tidak valid", "err", err)
		os.Exit(1)
	}
	if len(cfg.EnvOverrides) > 0 {
		// Hanya nama variabel yang dicatat, tidak pernah nilainya.
		log.Warn("variabel berikut diambil dari environment terminal, bukan dari backend/.env",
			"keys", cfg.EnvOverrides)
	}
	db, err := sql.Open("pgx", cfg.DatabaseURL)
	if err != nil {
		log.Error("buka database", "err", err)
		os.Exit(1)
	}
	defer db.Close()
	db.SetMaxOpenConns(25)
	db.SetMaxIdleConns(25)
	db.SetConnMaxLifetime(30 * time.Minute)

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	cmd := "serve"
	if len(os.Args) > 1 {
		cmd = os.Args[1]
	}
	switch cmd {
	case "serve":
		err = app.Run(ctx, cfg, db, log)
	case "migrate":
		err = postgres.New(db).Migrate(ctx)
	case "seed":
		err = app.Seed(ctx, cfg, db, log)
	default:
		log.Error("perintah tidak dikenal", "cmd", cmd)
		os.Exit(2)
	}
	if err != nil {
		log.Error("berhenti dengan error", "err", err)
		os.Exit(1)
	}
}
