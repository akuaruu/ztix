// Package postgres berisi implementasi repository di atas database/sql.
// Driver (pgx stdlib) hanya di-import di cmd/ztix, sehingga paket ini tetap
// bisa dikompilasi dan diuji tanpa dependency eksternal.
package postgres

import (
	"context"
	"database/sql"
	"embed"
	"errors"
	"fmt"
	"io/fs"
	"sort"
	"strings"

	"ztix/internal/domain"
)

//go:embed migrations/*.sql
var migrationFS embed.FS

type querier interface {
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

type txKey struct{}

// DB membungkus *sql.DB dan menyediakan transaksi yang dibawa lewat context,
// sehingga beberapa repository bisa ikut dalam satu transaksi.
type DB struct{ sql *sql.DB }

func New(db *sql.DB) *DB { return &DB{sql: db} }

func (d *DB) SQL() *sql.DB { return d.sql }

func (d *DB) q(ctx context.Context) querier {
	if tx, ok := ctx.Value(txKey{}).(*sql.Tx); ok {
		return tx
	}
	return d.sql
}

// WithinTx menjalankan fn di dalam satu transaksi READ COMMITTED.
// Bila ctx sudah membawa transaksi, fn ikut transaksi yang sama.
func (d *DB) WithinTx(ctx context.Context, fn func(ctx context.Context) error) error {
	if _, ok := ctx.Value(txKey{}).(*sql.Tx); ok {
		return fn(ctx)
	}
	tx, err := d.sql.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelReadCommitted})
	if err != nil {
		return err
	}
	if err := fn(context.WithValue(ctx, txKey{}, tx)); err != nil {
		_ = tx.Rollback()
		return err
	}
	return tx.Commit()
}

// Migrate menjalankan file migrasi yang belum pernah dijalankan, berurutan.
// migrationLockKey adalah kunci advisory lock agar beberapa instance yang start
// bersamaan tidak menjalankan migrasi yang sama dua kali.
const migrationLockKey = 0x5a546978 // "ZTix"

// Migrate menjalankan file migrations/*.sql yang belum tercatat, berurutan.
// Setiap file berjalan dalam transaksi yang memegang pg_advisory_xact_lock,
// lalu memeriksa ulang schema_migrations di dalam kunci tersebut.
func (d *DB) Migrate(ctx context.Context) error {
	files, err := fs.Glob(migrationFS, "migrations/*.sql")
	if err != nil {
		return err
	}
	sort.Strings(files)
	for _, f := range files {
		version := strings.TrimSuffix(strings.TrimPrefix(f, "migrations/"), ".sql")
		body, err := migrationFS.ReadFile(f)
		if err != nil {
			return err
		}
		err = d.WithinTx(ctx, func(ctx context.Context) error {
			q := d.q(ctx)
			if _, err := q.ExecContext(ctx, `SELECT pg_advisory_xact_lock($1)`, migrationLockKey); err != nil {
				return err
			}
			if _, err := q.ExecContext(ctx, `CREATE TABLE IF NOT EXISTS schema_migrations (
				version text PRIMARY KEY, applied_at timestamptz NOT NULL DEFAULT now())`); err != nil {
				return err
			}
			var exists bool
			if err := q.QueryRowContext(ctx,
				`SELECT EXISTS (SELECT 1 FROM schema_migrations WHERE version = $1)`, version).Scan(&exists); err != nil {
				return err
			}
			if exists {
				return nil
			}
			if _, err := q.ExecContext(ctx, string(body)); err != nil {
				return fmt.Errorf("migrasi %s: %w", version, err)
			}
			_, err := q.ExecContext(ctx, `INSERT INTO schema_migrations (version) VALUES ($1)`, version)
			return err
		})
		if err != nil {
			return err
		}
	}
	return nil
}

func notFound(err error) error {
	if errors.Is(err, sql.ErrNoRows) {
		return domain.ErrNotFound
	}
	return err
}
