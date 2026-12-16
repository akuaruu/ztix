package integration

import (
	"context"
	"testing"

	"ztix/internal/store/postgres"
)

// Migrasi dijalankan sekali di TestMain. Menjalankannya lagi, termasuk dari
// beberapa instance sekaligus, tidak boleh mengulang file yang sudah tercatat.
func TestMigrationsIdempotentUnderConcurrency(t *testing.T) {
	before := scalar[int](t, `SELECT count(*) FROM schema_migrations`)
	if before < 4 {
		t.Fatalf("schema_migrations harus mencatat minimal 0001 sampai 0004, dapat %d", before)
	}
	errs := make(chan error, 4)
	parallel(4, func(int) { errs <- postgres.New(testDB).Migrate(context.Background()) })
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatalf("migrasi ulang gagal: %v", err)
		}
	}
	if after := scalar[int](t, `SELECT count(*) FROM schema_migrations`); after != before {
		t.Fatalf("migrasi ulang menambah catatan: %d -> %d", before, after)
	}
	for _, table := range []string{"checkin_logs", "event_banners"} {
		if !scalar[bool](t, `SELECT to_regclass($1) IS NOT NULL`, table) {
			t.Fatalf("tabel %s tidak ada setelah migrasi", table)
		}
	}
}
