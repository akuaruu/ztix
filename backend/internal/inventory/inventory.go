// Package inventory berisi InventoryService beserta dua realisasinya:
// SeatInventory (zona kursi) dan QuotaInventory (zona berdiri).
// Sesuai Design Class Diagram (Gambar 7.2): realization ke InventoryService.
package inventory

import (
	"context"
	"fmt"
	"time"

	"ztix/internal/domain"
)

// Service = InventoryService pada design class diagram.
// Semua method dipanggil di dalam transaksi milik OrderService.
type Service interface {
	Hold(ctx context.Context, order domain.Order) (domain.HoldResult, error)
	Confirm(ctx context.Context, order domain.Order) error
	Release(ctx context.Context, order domain.Order) error
}

// ---------- Zona kursi ----------

type SeatStore interface {
	HoldIfAvailable(ctx context.Context, zoneID string, seatIDs []string, orderID string, until time.Time) (int, error)
	UnavailableAmong(ctx context.Context, zoneID string, seatIDs []string) ([]string, error)
	CountHeldBy(ctx context.Context, orderID string) (int, error)
	ConfirmHeld(ctx context.Context, orderID string) (int, error)
	ReleaseHeld(ctx context.Context, orderID string) (int, error)
}

type SeatInventory struct{ seats SeatStore }

func NewSeatInventory(s SeatStore) *SeatInventory { return &SeatInventory{seats: s} }

// Hold menahan semua kursi order sekaligus. Bila ada satu saja yang gagal,
// hasilnya Success=false dan pemanggil membatalkan transaksi sehingga tidak ada
// kursi yang tertahan (FR-09, AC-01).
func (s *SeatInventory) Hold(ctx context.Context, o domain.Order) (domain.HoldResult, error) {
	ids := o.SeatIDs()
	if len(ids) == 0 {
		return domain.HoldResult{}, domain.ErrEmptySelection
	}
	n, err := s.seats.HoldIfAvailable(ctx, o.ZoneID, ids, o.ID, o.HoldExpiresAt)
	if err != nil {
		return domain.HoldResult{}, err
	}
	if n == len(ids) {
		return domain.HoldResult{Success: true}, nil
	}
	bad, err := s.seats.UnavailableAmong(ctx, o.ZoneID, ids)
	if err != nil {
		return domain.HoldResult{}, err
	}
	if len(bad) == 0 { // id kursi tidak ada di zona ini
		bad = ids
	}
	return domain.HoldResult{Success: false, UnavailableSeats: bad}, nil
}

// Confirm mengubah kursi menjadi SOLD. Bila jumlah yang berhasil kurang dari
// jumlah kursi order, berarti sebagian kursi sudah diambil order lain setelah
// hold habis. OrderService menangani kasus ini sebagai NEEDS_REFUND (E6).
func (s *SeatInventory) Confirm(ctx context.Context, o domain.Order) error {
	want := len(o.SeatIDs())
	// Hitung dulu (dengan kunci baris) sebelum mengubah apa pun, supaya tidak
	// ada kursi yang terlanjur SOLD bila ternyata sebagian sudah hilang.
	held, err := s.seats.CountHeldBy(ctx, o.ID)
	if err != nil {
		return err
	}
	if held != want {
		return fmt.Errorf("hanya %d dari %d kursi masih ditahan: %w", held, want, domain.ErrSeatUnavailable)
	}
	n, err := s.seats.ConfirmHeld(ctx, o.ID)
	if err != nil {
		return err
	}
	if n != want {
		return fmt.Errorf("confirm %d dari %d kursi: %w", n, want, domain.ErrInvalidState)
	}
	return nil
}

func (s *SeatInventory) Release(ctx context.Context, o domain.Order) error {
	_, err := s.seats.ReleaseHeld(ctx, o.ID)
	return err
}

// ---------- Zona berdiri ----------

type QuotaStore interface {
	ReserveQuota(ctx context.Context, zoneID string, qty int) (bool, error)
	CommitQuota(ctx context.Context, zoneID string, qty int) error
	ReleaseQuota(ctx context.Context, zoneID string, qty int) error
}

type QuotaInventory struct{ zones QuotaStore }

func NewQuotaInventory(z QuotaStore) *QuotaInventory { return &QuotaInventory{zones: z} }

func (q *QuotaInventory) Hold(ctx context.Context, o domain.Order) (domain.HoldResult, error) {
	qty := len(o.Items)
	if qty == 0 {
		return domain.HoldResult{}, domain.ErrEmptySelection
	}
	ok, err := q.zones.ReserveQuota(ctx, o.ZoneID, qty)
	if err != nil {
		return domain.HoldResult{}, err
	}
	return domain.HoldResult{Success: ok}, nil
}

func (q *QuotaInventory) Confirm(ctx context.Context, o domain.Order) error {
	return q.zones.CommitQuota(ctx, o.ZoneID, len(o.Items))
}

func (q *QuotaInventory) Release(ctx context.Context, o domain.Order) error {
	return q.zones.ReleaseQuota(ctx, o.ZoneID, len(o.Items))
}
