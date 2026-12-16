package postgres

import (
	"context"
	"time"

	"ztix/internal/domain"
)

// SeatRepository mengimplementasikan inventory.SeatStore.
type SeatRepository struct{ db *DB }

func NewSeatRepository(db *DB) *SeatRepository { return &SeatRepository{db: db} }

// HoldIfAvailable menahan kursi untuk orderID sampai `until`.
//
// Langkah:
//  1. Kunci baris kursi dengan SELECT ... FOR UPDATE, URUT berdasarkan id.
//     Urutan kunci yang sama untuk semua transaksi mencegah deadlock saat dua
//     order memilih kursi yang beririsan.
//  2. Ubah status menjadi HELD hanya untuk kursi yang AVAILABLE, atau HELD tapi
//     held_until-nya sudah lewat (lazy expiry, temuan T4).
//
// Mengembalikan jumlah kursi yang berhasil ditahan. Pemanggil WAJIB berada di
// dalam transaksi dan membatalkannya bila jumlahnya kurang dari yang diminta
// (aturan "semua atau tidak sama sekali", FR-09).
func (r *SeatRepository) HoldIfAvailable(ctx context.Context, zoneID string, seatIDs []string, orderID string, until time.Time) (int, error) {
	q := r.db.q(ctx)
	rows, err := q.QueryContext(ctx,
		`SELECT id FROM seats WHERE zone_id = $1 AND id = ANY($2) ORDER BY id FOR UPDATE`,
		zoneID, seatIDs)
	if err != nil {
		return 0, err
	}
	rows.Close()

	res, err := q.ExecContext(ctx, `
		UPDATE seats
		   SET status = 'HELD', held_by_order = $3, held_until = $4
		 WHERE zone_id = $1 AND id = ANY($2)
		   AND (status = 'AVAILABLE' OR (status = 'HELD' AND held_until <= now()))`,
		zoneID, seatIDs, orderID, until)
	if err != nil {
		return 0, err
	}
	n, err := res.RowsAffected()
	return int(n), err
}

// UnavailableAmong mengembalikan kursi dari daftar yang saat ini tidak bisa ditahan.
func (r *SeatRepository) UnavailableAmong(ctx context.Context, zoneID string, seatIDs []string) ([]string, error) {
	rows, err := r.db.q(ctx).QueryContext(ctx, `
		SELECT id FROM seats
		 WHERE zone_id = $1 AND id = ANY($2)
		   AND NOT (status = 'AVAILABLE' OR (status = 'HELD' AND held_until <= now()))`,
		zoneID, seatIDs)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		out = append(out, id)
	}
	return out, rows.Err()
}

// CountHeldBy menghitung kursi yang masih ditahan orderID dan mengunci barisnya.
func (r *SeatRepository) CountHeldBy(ctx context.Context, orderID string) (int, error) {
	var n int
	err := r.db.q(ctx).QueryRowContext(ctx, `
		SELECT count(*) FROM (
			SELECT id FROM seats WHERE held_by_order = $1 AND status = 'HELD' ORDER BY id FOR UPDATE
		) s`, orderID).Scan(&n)
	return n, err
}

// ConfirmHeld mengubah kursi yang masih ditahan orderID menjadi SOLD.
func (r *SeatRepository) ConfirmHeld(ctx context.Context, orderID string) (int, error) {
	res, err := r.db.q(ctx).ExecContext(ctx, `
		UPDATE seats SET status = 'SOLD', held_until = NULL
		 WHERE held_by_order = $1 AND status = 'HELD'`, orderID)
	if err != nil {
		return 0, err
	}
	n, err := res.RowsAffected()
	return int(n), err
}

// ReleaseHeld melepas kursi yang MASIH ditahan orderID. Kursi yang sudah
// diambil order lain (lewat lazy expiry) tidak tersentuh.
func (r *SeatRepository) ReleaseHeld(ctx context.Context, orderID string) (int, error) {
	res, err := r.db.q(ctx).ExecContext(ctx, `
		UPDATE seats SET status = 'AVAILABLE', held_by_order = NULL, held_until = NULL
		 WHERE held_by_order = $1 AND status = 'HELD'`, orderID)
	if err != nil {
		return 0, err
	}
	n, err := res.RowsAffected()
	return int(n), err
}

// ZoneRepository mengimplementasikan inventory.QuotaStore untuk zona berdiri.
type ZoneRepository struct{ db *DB }

func NewZoneRepository(db *DB) *ZoneRepository { return &ZoneRepository{db: db} }

// ReserveQuota menambah held_count bila sisa kuota cukup. Satu UPDATE bersyarat
// sudah atomik, sehingga dua pembeli tidak bisa melampaui kapasitas.
func (r *ZoneRepository) ReserveQuota(ctx context.Context, zoneID string, qty int) (bool, error) {
	res, err := r.db.q(ctx).ExecContext(ctx, `
		UPDATE zones SET held_count = held_count + $2
		 WHERE id = $1 AND type = 'STANDING' AND capacity - held_count - sold_count >= $2`,
		zoneID, qty)
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	return n == 1, err
}

func (r *ZoneRepository) CommitQuota(ctx context.Context, zoneID string, qty int) error {
	res, err := r.db.q(ctx).ExecContext(ctx, `
		UPDATE zones SET held_count = held_count - $2, sold_count = sold_count + $2
		 WHERE id = $1 AND held_count >= $2`, zoneID, qty)
	return mustOne(res, err)
}

func (r *ZoneRepository) ReleaseQuota(ctx context.Context, zoneID string, qty int) error {
	res, err := r.db.q(ctx).ExecContext(ctx, `
		UPDATE zones SET held_count = held_count - $2
		 WHERE id = $1 AND held_count >= $2`, zoneID, qty)
	return mustOne(res, err)
}

func mustOne(res interface{ RowsAffected() (int64, error) }, err error) error {
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if n != 1 {
		return domain.ErrInvalidState
	}
	return nil
}
