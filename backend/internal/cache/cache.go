// Package cache menyediakan cache baca (cache-aside) di depan PostgreSQL dan
// rate limiter bersama, keduanya disimpan di Redis.
//
// Aturan yang dijaga paket ini (lihat docs/system-design/08-cache-redis.md):
//
//   - Cache bukan sumber kebenaran. Hold kursi, kuota, status order, dan
//     pembayaran tetap diputuskan di PostgreSQL dengan kunci baris (NFR-01).
//     Data dari cache hanya dipakai untuk tampilan dan selalu punya TTL pendek.
//   - Fail-open: bila Redis mati atau lambat, permintaan tetap dilayani dari
//     database. Gangguan Redis tidak boleh menghentikan penjualan tiket.
//   - Jangan dipanggil di dalam WithinTx. Redis adalah sistem eksternal, dan
//     invalidasi baru boleh dilakukan setelah transaksi commit.
//   - Permintaan serentak untuk kunci yang sama digabung (singleflight), agar
//     kunci yang baru kedaluwarsa tidak memicu ratusan query sekaligus.
package cache

import (
	"context"
	"errors"
	"log/slog"
	"math/rand/v2"
	"sync/atomic"
	"time"

	"golang.org/x/sync/singleflight"

	"ztix/internal/domain"
)

// ErrMiss dikembalikan Store bila kunci tidak ada.
var ErrMiss = errors.New("cache miss")

// ErrUnavailable dikembalikan Store saat Redis sedang dianggap mati (circuit
// breaker terbuka), sehingga permintaan langsung jatuh ke database tanpa
// menunggu timeout.
var ErrUnavailable = errors.New("cache tidak tersedia")

// Store adalah penyimpanan kunci-nilai di belakang Cache. Implementasinya
// Redis untuk produksi dan Memory untuk test.
type Store interface {
	Get(ctx context.Context, key string) ([]byte, error)
	Set(ctx context.Context, key string, val []byte, ttl time.Duration) error
	Del(ctx context.Context, keys ...string) error
	// AddToSet menambah anggota ke himpunan dan memperpanjang umurnya.
	AddToSet(ctx context.Context, set, member string, ttl time.Duration) error
	// TakeSet mengambil semua anggota himpunan lalu menghapus himpunannya.
	TakeSet(ctx context.Context, set string) ([]string, error)
}

const (
	tagNotFound byte = 0
	tagValue    byte = 1

	// NegativeTTL membatasi umur penanda "tidak ditemukan", agar ID acak yang
	// dikirim berulang tidak selalu sampai ke database, tetapi data yang baru
	// dibuat juga cepat terlihat.
	NegativeTTL = 5 * time.Second

	// loadTimeout membatasi query database yang dijalankan untuk mengisi cache.
	// Query ini dilepas dari context request (lihat Fetch), jadi butuh batas sendiri.
	loadTimeout = 10 * time.Second

	errLogEvery = 30 * time.Second
)

// Cache adalah cache-aside dengan singleflight, TTL ber-jitter, penanda
// "tidak ditemukan", dan fail-open. Nilai nil atau Cache tanpa Store tetap
// bisa dipakai: setiap Fetch langsung memanggil load (hanya digabung
// singleflight), sehingga aplikasi berjalan sama persis tanpa Redis.
type Cache struct {
	store Store
	log   *slog.Logger
	sf    singleflight.Group

	hits, misses, errs atomic.Uint64
	lastErrLog         atomic.Int64
}

// New membuat Cache. store nil berarti cache dimatikan.
func New(store Store, log *slog.Logger) *Cache {
	if log == nil {
		log = slog.Default()
	}
	return &Cache{store: store, log: log}
}

// Enabled bernilai true bila ada Store di belakang Cache.
func (c *Cache) Enabled() bool { return c != nil && c.store != nil }

// Stats mengembalikan jumlah hit, miss, dan galat Redis sejak start.
func (c *Cache) Stats() (hits, misses, errs uint64) {
	return c.hits.Load(), c.misses.Load(), c.errs.Load()
}

// Fetch mengembalikan nilai kunci dari cache, atau memanggil load lalu
// menyimpan hasilnya selama ttl (±10%). Galat domain.ErrNotFound dari load
// ikut di-cache selama paling lama NegativeTTL. Galat lain tidak di-cache.
//
// load dijalankan dengan context yang dilepas dari pembatalan request, karena
// hasilnya dibagi ke semua pemanggil yang sedang menunggu kunci yang sama.
// Pemanggil yang context-nya batal berhenti menunggu tanpa membatalkan load.
func (c *Cache) Fetch(ctx context.Context, key string, ttl time.Duration, load func(context.Context) ([]byte, error)) ([]byte, error) {
	if c == nil {
		return load(ctx)
	}
	if c.store != nil {
		v, err := c.store.Get(ctx, key)
		switch {
		case err == nil && len(v) > 0:
			c.hits.Add(1)
			if v[0] == tagNotFound {
				return nil, domain.ErrNotFound
			}
			return v[1:], nil
		case err != nil && !errors.Is(err, ErrMiss):
			c.fail("get", err)
		}
		c.misses.Add(1)
	}
	ch := c.sf.DoChan(key, func() (any, error) {
		lctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), loadTimeout)
		defer cancel()
		v, err := load(lctx)
		if c.store != nil {
			switch {
			case err == nil:
				c.set(lctx, key, append([]byte{tagValue}, v...), ttl)
			case errors.Is(err, domain.ErrNotFound):
				c.set(lctx, key, []byte{tagNotFound}, min(ttl, NegativeTTL))
			}
		}
		return v, err
	})
	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	case r := <-ch:
		if r.Err != nil {
			return nil, r.Err
		}
		return r.Val.([]byte), nil
	}
}

// Invalidate menghapus kunci. Dipanggil setelah transaksi commit. Kegagalan
// hanya dicatat: data basi paling lama bertahan sepanjang TTL kuncinya.
func (c *Cache) Invalidate(ctx context.Context, keys ...string) {
	if c == nil || len(keys) == 0 {
		return
	}
	// Permintaan berikutnya memulai load baru, tidak ikut menunggu load lama
	// yang mungkin membaca data sebelum perubahan.
	for _, k := range keys {
		c.sf.Forget(k)
	}
	if c.store == nil {
		return
	}
	if err := c.store.Del(ctx, keys...); err != nil {
		c.fail("del", err)
	}
}

// Track mencatat kunci sebagai anggota kelompok, misalnya semua session milik
// satu pengguna, agar bisa dihapus sekaligus dengan InvalidateSet.
func (c *Cache) Track(ctx context.Context, set, key string, ttl time.Duration) {
	if !c.Enabled() {
		return
	}
	if err := c.store.AddToSet(ctx, set, key, ttl); err != nil {
		c.fail("track", err)
	}
}

// InvalidateSet menghapus semua kunci anggota kelompok beserta kelompoknya.
func (c *Cache) InvalidateSet(ctx context.Context, set string) {
	if !c.Enabled() {
		return
	}
	keys, err := c.store.TakeSet(ctx, set)
	if err != nil {
		c.fail("take-set", err)
		return
	}
	c.Invalidate(ctx, keys...)
}

func (c *Cache) set(ctx context.Context, key string, v []byte, ttl time.Duration) {
	if err := c.store.Set(ctx, key, v, Jitter(ttl)); err != nil {
		c.fail("set", err)
	}
}

// fail mencatat galat Redis paling sering sekali per 30 detik, agar Redis yang
// mati tidak membanjiri log di setiap request.
func (c *Cache) fail(op string, err error) {
	n := c.errs.Add(1)
	now := time.Now().UnixNano()
	last := c.lastErrLog.Load()
	if now-last < int64(errLogEvery) || !c.lastErrLog.CompareAndSwap(last, now) {
		return
	}
	c.log.Warn("cache Redis bermasalah, permintaan dilayani dari database", "op", op, "err", err, "total_galat", n)
}

// Jitter mengacak TTL ±10%, agar kunci yang diisi bersamaan tidak kedaluwarsa
// bersamaan (cache stampede).
func Jitter(ttl time.Duration) time.Duration {
	if ttl <= 0 {
		return ttl
	}
	d := time.Duration(float64(ttl) * (0.9 + 0.2*rand.Float64()))
	return max(d, time.Millisecond)
}
