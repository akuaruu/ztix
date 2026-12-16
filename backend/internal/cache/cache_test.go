package cache

import (
	"context"
	"errors"
	"net"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"ztix/internal/domain"
)

// Cache-aside: miss memanggil load sekali, hit tidak memanggil load, dan
// Invalidate membuat load berikutnya membaca ulang.
func TestFetchHitMissInvalidate(t *testing.T) {
	ctx := context.Background()
	c := New(NewMemory(), nil)
	var calls atomic.Int32
	load := func(context.Context) ([]byte, error) {
		calls.Add(1)
		return []byte("peta-kursi"), nil
	}
	for range 3 {
		v, err := c.Fetch(ctx, "seatmap:z1", time.Minute, load)
		if err != nil || string(v) != "peta-kursi" {
			t.Fatalf("Fetch: %q %v", v, err)
		}
	}
	if calls.Load() != 1 {
		t.Fatalf("load harus sekali, dapat %d", calls.Load())
	}
	c.Invalidate(ctx, "seatmap:z1")
	if _, err := c.Fetch(ctx, "seatmap:z1", time.Minute, load); err != nil || calls.Load() != 2 {
		t.Fatalf("setelah invalidasi load harus dipanggil lagi: calls=%d err=%v", calls.Load(), err)
	}
	if h, m, _ := c.Stats(); h != 2 || m != 2 {
		t.Fatalf("statistik hit=%d miss=%d", h, m)
	}
}

// ID yang tidak ada di-cache sebentar sebagai NotFound; galat lain tidak di-cache.
func TestFetchNegativeCaching(t *testing.T) {
	ctx := context.Background()
	mem := NewMemory()
	c := New(mem, nil)
	var calls atomic.Int32
	notFound := func(context.Context) ([]byte, error) { calls.Add(1); return nil, domain.ErrNotFound }
	for range 2 {
		if _, err := c.Fetch(ctx, "event:x", time.Minute, notFound); !errors.Is(err, domain.ErrNotFound) {
			t.Fatalf("harus NotFound, dapat %v", err)
		}
	}
	if calls.Load() != 1 {
		t.Fatalf("NotFound harus di-cache, load dipanggil %d kali", calls.Load())
	}
	// Penanda NotFound tidak boleh hidup lebih lama dari NegativeTTL.
	base := time.Now()
	mem.SetNow(func() time.Time { return base.Add(NegativeTTL + NegativeTTL/2) })
	if mem.Has("event:x") {
		t.Fatal("penanda NotFound melebihi NegativeTTL")
	}

	boom := errors.New("db putus")
	failing := func(context.Context) ([]byte, error) { calls.Add(1); return nil, boom }
	for range 2 {
		if _, err := c.Fetch(ctx, "event:y", time.Minute, failing); !errors.Is(err, boom) {
			t.Fatalf("galat database harus diteruskan, dapat %v", err)
		}
	}
	if mem.Has("event:y") {
		t.Fatal("galat selain NotFound tidak boleh di-cache")
	}
}

// Singleflight: 50 permintaan serentak untuk kunci yang kosong hanya memicu
// satu query ke database.
func TestFetchCoalescesConcurrentMisses(t *testing.T) {
	c := New(NewMemory(), nil)
	var calls atomic.Int32
	release := make(chan struct{})
	load := func(context.Context) ([]byte, error) {
		calls.Add(1)
		<-release
		return []byte("ok"), nil
	}
	var wg sync.WaitGroup
	for range 50 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if v, err := c.Fetch(context.Background(), "event:list", time.Minute, load); err != nil || string(v) != "ok" {
				t.Errorf("Fetch: %q %v", v, err)
			}
		}()
	}
	time.Sleep(50 * time.Millisecond)
	close(release)
	wg.Wait()
	if calls.Load() != 1 {
		t.Fatalf("load harus sekali untuk permintaan serentak, dapat %d", calls.Load())
	}
}

// Fail-open: Redis mati tidak membuat permintaan gagal, dan tanpa Store
// Fetch langsung membaca database.
func TestFetchFailOpen(t *testing.T) {
	ctx := context.Background()
	mem := NewMemory()
	mem.Fail = errors.New("connection refused")
	c := New(mem, nil)
	var calls atomic.Int32
	load := func(context.Context) ([]byte, error) { calls.Add(1); return []byte("db"), nil }
	for range 2 {
		if v, err := c.Fetch(ctx, "k", time.Minute, load); err != nil || string(v) != "db" {
			t.Fatalf("Redis mati harus jatuh ke database: %q %v", v, err)
		}
	}
	c.Invalidate(ctx, "k")
	c.InvalidateSet(ctx, "s")
	if calls.Load() != 2 {
		t.Fatalf("setiap permintaan harus ke database saat Redis mati, dapat %d", calls.Load())
	}
	if _, _, errs := c.Stats(); errs == 0 {
		t.Fatal("galat Redis harus dihitung")
	}

	var nilCache *Cache
	if v, err := nilCache.Fetch(ctx, "k", time.Minute, load); err != nil || string(v) != "db" {
		t.Fatalf("Cache nil harus langsung memanggil load: %q %v", v, err)
	}
	if New(nil, nil).Enabled() {
		t.Fatal("Cache tanpa Store harus nonaktif")
	}
}

// Pemanggil yang membatalkan request berhenti menunggu tanpa membatalkan load
// milik pemanggil lain.
func TestFetchCallerCancelDoesNotCancelLoad(t *testing.T) {
	c := New(NewMemory(), nil)
	release := make(chan struct{})
	var loadErr atomic.Value
	load := func(ctx context.Context) ([]byte, error) {
		<-release
		loadErr.Store(ctx.Err() == nil)
		return []byte("ok"), nil
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { _, err := c.Fetch(ctx, "k", time.Minute, load); done <- err }()
	time.Sleep(20 * time.Millisecond)
	cancel()
	if err := <-done; !errors.Is(err, context.Canceled) {
		t.Fatalf("pemanggil yang batal harus mendapat context.Canceled, dapat %v", err)
	}
	close(release)
	v, err := c.Fetch(context.Background(), "k", time.Minute, load)
	if err != nil || string(v) != "ok" || loadErr.Load() != true {
		t.Fatalf("load harus selesai walau pemanggil pertama batal: %q %v", v, err)
	}
}

func TestTrackAndInvalidateSet(t *testing.T) {
	ctx := context.Background()
	mem := NewMemory()
	c := New(mem, nil)
	for _, k := range []string{"session:a", "session:b"} {
		if _, err := c.Fetch(ctx, k, time.Minute, func(context.Context) ([]byte, error) { return []byte("u1"), nil }); err != nil {
			t.Fatal(err)
		}
		c.Track(ctx, "user-sessions:u1", k, time.Minute)
	}
	c.InvalidateSet(ctx, "user-sessions:u1")
	if mem.Has("session:a") || mem.Has("session:b") {
		t.Fatal("semua session pengguna harus terhapus")
	}
}

func TestJitterStaysWithinTenPercent(t *testing.T) {
	for range 1000 {
		d := Jitter(10 * time.Second)
		if d < 9*time.Second || d > 11*time.Second {
			t.Fatalf("jitter di luar ±10%%: %v", d)
		}
	}
	if Jitter(0) != 0 {
		t.Fatal("TTL 0 tidak boleh diubah")
	}
}

// Circuit breaker: setelah Redis tidak bisa dihubungi, operasi berikutnya
// langsung ditolak tanpa menunggu timeout, lalu dicoba lagi setelah breakerOpen.
func TestRedisCircuitBreaker(t *testing.T) {
	ctx := context.Background()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := ln.Addr().String()
	_ = ln.Close() // port tertutup: koneksi ditolak
	r, err := NewRedis(RedisConfig{URL: "redis://" + addr + "/0"})
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	now := time.Now()
	r.now = func() time.Time { return now }
	if _, err := r.Get(ctx, "a"); err == nil || errors.Is(err, ErrUnavailable) {
		t.Fatalf("galat pertama harus galat jaringan, dapat %v", err)
	}
	start := time.Now()
	if _, err := r.Get(ctx, "a"); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("breaker harus terbuka, dapat %v", err)
	}
	if _, err := r.Allow(ctx, "auth", "ip:1", 1, 1); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("limiter juga harus melewati Redis saat breaker terbuka, dapat %v", err)
	}
	if time.Since(start) > 50*time.Millisecond {
		t.Fatal("saat breaker terbuka Redis tidak boleh dihubungi")
	}
	now = now.Add(breakerOpen + time.Second)
	if err := r.guard(); err != nil {
		t.Fatalf("breaker harus tertutup lagi setelah %v", breakerOpen)
	}
	// Request yang dibatalkan pemanggil tidak membuka breaker.
	cctx, cancel := context.WithCancel(ctx)
	cancel()
	_, _ = r.Get(cctx, "a")
	if err := r.guard(); err != nil {
		t.Fatal("pembatalan oleh pemanggil tidak boleh membuka breaker")
	}
}
func TestNewRedisRejectsBadConfig(t *testing.T) {
	if _, err := NewRedis(RedisConfig{URL: "http://x"}); err == nil {
		t.Fatal("skema selain redis/rediss harus ditolak")
	}
	if _, err := NewRedis(RedisConfig{URL: "redis://:rahasia@cache.contoh.id:6379/0", RequireTLS: true}); err == nil {
		t.Fatal("redis:// harus ditolak bila TLS wajib")
	} else if strings.Contains(err.Error(), "rahasia") {
		t.Fatal("pesan galat tidak boleh memuat password")
	}
	if _, err := NewRedis(RedisConfig{URL: "rediss://cache.contoh.id:6380/0", RequireTLS: true}); err != nil {
		t.Fatalf("rediss:// harus diterima: %v", err)
	}
}
