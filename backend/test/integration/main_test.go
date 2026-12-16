package integration

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"regexp"
	"testing"
	"time"

	embeddedpostgres "github.com/fergusstrange/embedded-postgres"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/stdlib"

	"ztix/internal/auth"
	"ztix/internal/store/postgres"
)

// itPassword dipakai semua akun test. Hash-nya dihitung sekali di TestMain
// karena PBKDF2 600.000 iterasi lambat bila diulang untuk puluhan akun.
const itPassword = "integrasi-ztix-12345"

var (
	testDB       *sql.DB
	itPasswordPH string
)

// TestMain menyiapkan satu database untuk seluruh test:
//   - Bila ZTIX_TEST_DATABASE_URL diisi, test memakai database itu di schema
//     baru bernama ztix_it_<acak> yang dihapus lagi di akhir. Variabel ini
//     sengaja berbeda dari DATABASE_URL agar backend/.env tidak terpakai.
//   - Bila kosong, test menjalankan PostgreSQL embedded di folder sementara.
//
// Migrasi dijalankan dengan fungsi yang sama dengan aplikasi (postgres.Migrate).
func TestMain(m *testing.M) {
	os.Exit(run(m))
}

func run(m *testing.M) int {
	ctx := context.Background()
	var cleanup func()
	var err error
	if url := os.Getenv("ZTIX_TEST_DATABASE_URL"); url != "" {
		testDB, cleanup, err = openSchema(ctx, url)
	} else {
		testDB, cleanup, err = startEmbedded()
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "database test tidak bisa disiapkan:", err)
		return 1
	}
	defer cleanup()

	if err := postgres.New(testDB).Migrate(ctx); err != nil {
		fmt.Fprintln(os.Stderr, "migrasi gagal:", err)
		return 1
	}
	if itPasswordPH, err = auth.HashPassword(itPassword); err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	return m.Run()
}

func startEmbedded() (*sql.DB, func(), error) {
	port, err := freePort()
	if err != nil {
		return nil, nil, err
	}
	dir, err := os.MkdirTemp("", "ztix-it-")
	if err != nil {
		return nil, nil, err
	}
	pg := embeddedpostgres.NewDatabase(embeddedpostgres.DefaultConfig().
		Port(uint32(port)).
		Database("ztix_it").
		RuntimePath(filepath.Join(dir, "rt")).
		DataPath(filepath.Join(dir, "data")).
		StartTimeout(2 * time.Minute).
		Logger(io.Discard))
	if err := pg.Start(); err != nil {
		_ = os.RemoveAll(dir)
		return nil, nil, fmt.Errorf("start PostgreSQL embedded: %w", err)
	}
	db, err := sql.Open("pgx", fmt.Sprintf("postgres://postgres:postgres@127.0.0.1:%d/ztix_it?sslmode=disable", port))
	if err != nil {
		_ = pg.Stop()
		return nil, nil, err
	}
	db.SetMaxOpenConns(40)
	return db, func() {
		_ = db.Close()
		_ = pg.Stop()
		_ = os.RemoveAll(dir)
	}, nil
}

var schemaName = regexp.MustCompile(`^ztix_it_[0-9a-f]{12}$`)

func openSchema(ctx context.Context, url string) (*sql.DB, func(), error) {
	b := make([]byte, 6)
	if _, err := rand.Read(b); err != nil {
		return nil, nil, err
	}
	schema := "ztix_it_" + hex.EncodeToString(b)
	if !schemaName.MatchString(schema) { // nama schema disusun sendiri, tetap diperiksa sebelum masuk SQL
		return nil, nil, fmt.Errorf("nama schema tidak sah")
	}
	admin, err := sql.Open("pgx", url)
	if err != nil {
		return nil, nil, err
	}
	if _, err := admin.ExecContext(ctx, "CREATE SCHEMA "+schema); err != nil {
		_ = admin.Close()
		return nil, nil, fmt.Errorf("buat schema test: %w", err)
	}
	cfg, err := pgx.ParseConfig(url)
	if err != nil {
		_ = admin.Close()
		return nil, nil, err
	}
	cfg.RuntimeParams["search_path"] = schema
	db := stdlib.OpenDB(*cfg)
	db.SetMaxOpenConns(20)
	return db, func() {
		_ = db.Close()
		_, _ = admin.ExecContext(context.Background(), "DROP SCHEMA "+schema+" CASCADE")
		_ = admin.Close()
	}, nil
}

func freePort() (int, error) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return 0, err
	}
	defer l.Close()
	return l.Addr().(*net.TCPAddr).Port, nil
}
