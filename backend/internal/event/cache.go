package event

import (
	"context"
	"encoding/json"
	"time"

	"ztix/internal/domain"
)

// Cache adalah cache baca di depan database (cache-aside). Diimplementasikan
// cache.Cache di atas Redis. Data publik event dan peta kursi hanya untuk
// tampilan: hold kursi tetap diputuskan PostgreSQL dengan kunci baris
// (NFR-01), jadi data yang sedikit basi paling buruk berujung 409
// SEAT_UNAVAILABLE dan peta dimuat ulang.
type Cache interface {
	Fetch(ctx context.Context, key string, ttl time.Duration, load func(context.Context) ([]byte, error)) ([]byte, error)
	Invalidate(ctx context.Context, keys ...string)
}

// TTL cache. Peta kursi paling sering berubah saat war tiket, sehingga TTL-nya
// paling pendek; setiap hold, pembayaran, dan pelepasan juga menghapusnya.
const (
	ttlEventList = 15 * time.Second
	ttlEvent     = 5 * time.Second
	ttlSeatMap   = 2 * time.Second
)

func keyEventList() string           { return "event:list" }
func keyEvent(eventID string) string { return "event:" + eventID }
func keySeatMap(zoneID string) string {
	return "seatmap:" + zoneID
}

// noCache dipakai bila UseCache tidak dipanggil (test, seed).
type noCache struct{}

func (noCache) Fetch(ctx context.Context, _ string, _ time.Duration, load func(context.Context) ([]byte, error)) ([]byte, error) {
	return load(ctx)
}
func (noCache) Invalidate(context.Context, ...string) {}

// UseCache memasang cache untuk data publik event dan peta kursi.
func (s *Service) UseCache(c Cache) {
	if c != nil {
		s.cache = c
	}
}

func fetchJSON[T any](ctx context.Context, c Cache, key string, ttl time.Duration, load func(context.Context) (T, error)) (T, error) {
	var out T
	b, err := c.Fetch(ctx, key, ttl, func(ctx context.Context) ([]byte, error) {
		v, err := load(ctx)
		if err != nil {
			return nil, err
		}
		return json.Marshal(v)
	})
	if err != nil {
		return out, err
	}
	err = json.Unmarshal(b, &out)
	return out, err
}

type publicEvent struct {
	Event domain.Event
	Zones []domain.Zone
}

// publicSeatMap menyimpan status mentah beserta batas hold, bukan status
// efektif, agar lazy expiry (T4) tetap dihitung dengan jam saat dibaca.
type publicSeatMap struct {
	EventID   string
	Seats     []SeatView
	HeldUntil []*time.Time
}

// ZoneChanged dipanggil OrderService setelah transaksi hold, pembayaran,
// pembatalan, atau pelepasan commit, agar peta kursi dan sisa kuota yang
// tampil ke pembeli lain langsung diperbarui.
func (s *Service) ZoneChanged(ctx context.Context, eventID, zoneID string) {
	s.cache.Invalidate(ctx, keySeatMap(zoneID), keyEvent(eventID))
}

// eventChanged menghapus cache event dan daftar event setelah perubahan yang
// terlihat publik (zona baru, gambar, status tayang).
func (s *Service) eventChanged(ctx context.Context, eventID string, zoneIDs ...string) {
	keys := []string{keyEventList(), keyEvent(eventID)}
	for _, z := range zoneIDs {
		keys = append(keys, keySeatMap(z))
	}
	s.cache.Invalidate(ctx, keys...)
}
