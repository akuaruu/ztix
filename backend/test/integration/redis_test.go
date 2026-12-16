package integration

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"

	"ztix/internal/cache"
	"ztix/internal/domain"
)

func newMiniRedis(t *testing.T) (*miniredis.Miniredis, *cache.Redis) {
	t.Helper()
	mr := miniredis.RunT(t)
	r, err := cache.NewRedis(cache.RedisConfig{URL: "redis://" + mr.Addr() + "/0", KeyPrefix: "test:"})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = r.Close() })
	return mr, r
}

// Adaptor Redis: kunci berawalan dan berversi, TTL terpasang, dan himpunan
// session bisa diambil lalu dihapus sekaligus.
func TestRedisStore(t *testing.T) {
	ctx := context.Background()
	mr, r := newMiniRedis(t)
	if err := r.Ping(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := r.Get(ctx, "a"); !errors.Is(err, cache.ErrMiss) {
		t.Fatalf("kunci kosong harus ErrMiss, dapat %v", err)
	}
	if err := r.Set(ctx, "a", []byte("1"), time.Minute); err != nil {
		t.Fatal(err)
	}
	if !mr.Exists("test:v1:a") || mr.TTL("test:v1:a") != time.Minute {
		t.Fatalf("kunci harus berawalan test:v1: dengan TTL, kunci yang ada: %v", mr.Keys())
	}
	if v, err := r.Get(ctx, "a"); err != nil || string(v) != "1" {
		t.Fatalf("Get: %q %v", v, err)
	}
	_ = r.Set(ctx, "b", []byte("2"), time.Minute)
	if err := r.Del(ctx, "a", "b"); err != nil || mr.Exists("test:v1:a") || mr.Exists("test:v1:b") {
		t.Fatalf("Del: %v %v", err, mr.Keys())
	}
	_ = r.AddToSet(ctx, "s", "x", time.Minute)
	_ = r.AddToSet(ctx, "s", "y", time.Minute)
	got, err := r.TakeSet(ctx, "s")
	if err != nil || len(got) != 2 || mr.Exists("test:v1:s") {
		t.Fatalf("TakeSet: %v %v %v", got, err, mr.Keys())
	}
}

// Token bucket di Redis: burst habis lalu ditolak, kunci lain tidak terdampak,
// dan alamat IP tidak tersimpan apa adanya.
func TestRedisTokenBucket(t *testing.T) {
	ctx := context.Background()
	mr, r := newMiniRedis(t)
	for i := range 3 {
		ok, err := r.Allow(ctx, "auth", "ip:203.0.113.7", 10.0/60, 3)
		if err != nil || !ok {
			t.Fatalf("permintaan %d harus lolos: %v %v", i+1, ok, err)
		}
	}
	if ok, err := r.Allow(ctx, "auth", "ip:203.0.113.7", 10.0/60, 3); err != nil || ok {
		t.Fatalf("permintaan keempat harus ditolak: %v %v", ok, err)
	}
	if ok, _ := r.Allow(ctx, "auth", "ip:198.51.100.1", 10.0/60, 3); !ok {
		t.Fatal("IP lain tidak boleh terdampak")
	}
	if ok, _ := r.Allow(ctx, "order", "ip:203.0.113.7", 10.0/60, 3); !ok {
		t.Fatal("limiter lain untuk kunci yang sama tidak boleh terdampak")
	}
	for _, k := range mr.Keys() {
		if strings.Contains(k, "203.0.113.7") || strings.Contains(k, "198.51.100.1") {
			t.Fatalf("alamat IP tersimpan apa adanya di kunci %q", k)
		}
		if mr.TTL(k) <= 0 {
			t.Fatalf("kunci limiter %q harus punya TTL", k)
		}
	}
}

type seatStatus struct {
	ID     string            `json:"id"`
	Status domain.SeatStatus `json:"status"`
}

func seatOf(t *testing.T, c *client, zoneID, seatID string) domain.SeatStatus {
	t.Helper()
	r := c.get("/api/zones/" + zoneID + "/seats")
	if r.status != http.StatusOK {
		t.Fatalf("peta kursi: %d %s", r.status, r.body)
	}
	var seats []seatStatus
	r.json(t, &seats)
	for _, s := range seats {
		if s.ID == seatID {
			return s.Status
		}
	}
	t.Fatalf("kursi %s tidak ada di peta", seatID)
	return ""
}

func remainingQuota(t *testing.T, c *client, eventID, zoneID string) int {
	t.Helper()
	r := c.get("/api/events/" + eventID)
	if r.status != http.StatusOK {
		t.Fatalf("detail event: %d %s", r.status, r.body)
	}
	var body struct {
		Zones []struct {
			ID             string `json:"id"`
			RemainingQuota int    `json:"remainingQuota"`
		} `json:"zones"`
	}
	r.json(t, &body)
	for _, z := range body.Zones {
		if z.ID == zoneID {
			return z.RemainingQuota
		}
	}
	t.Fatalf("zona %s tidak ada", zoneID)
	return 0
}

// NFR-01 dengan cache aktif: peta kursi dan sisa kuota yang sudah di-cache
// langsung berubah setelah hold commit, tanpa menunggu TTL, dan pembeli
// kedua tetap ditolak oleh database walau sempat melihat peta lama.
func TestCacheInvalidatedAfterHold(t *testing.T) {
	e := newEnv(t)
	ev := e.publishedEvent(eventOpts{standingCapacity: 10})
	a := e.session(e.user(domain.RoleBuyer))
	b := e.session(e.user(domain.RoleBuyer))

	if st := seatOf(t, b, ev.Seated, ev.Seats[0]); st != domain.SeatAvailable {
		t.Fatalf("kursi awal harus tersedia, dapat %s", st)
	}
	if q := remainingQuota(t, b, ev.ID, ev.Standing); q != 10 {
		t.Fatalf("sisa kuota awal 10, dapat %d", q)
	}
	if !hasKeyPrefix(e.redis, "ztix:v1:seatmap:") || !hasKeyPrefix(e.redis, "ztix:v1:event:") {
		t.Fatalf("peta kursi dan detail event harus tersimpan di Redis: %v", e.redis.Keys())
	}

	if _, r := a.createOrder(ev.Seated, domain.Selection{SeatIDs: ev.Seats[:1]}); r.status != http.StatusCreated {
		t.Fatalf("hold A: %d %s", r.status, r.body)
	}
	if st := seatOf(t, b, ev.Seated, ev.Seats[0]); st != domain.SeatHeld {
		t.Fatalf("setelah hold, peta harus langsung menampilkan HELD, dapat %s", st)
	}
	if _, r := b.createOrder(ev.Seated, domain.Selection{SeatIDs: ev.Seats[:1]}); r.status != http.StatusConflict {
		t.Fatalf("pembeli kedua harus 409, dapat %d", r.status)
	}

	o, r := a.createOrder(ev.Standing, domain.Selection{Quantity: 2})
	if r.status != http.StatusCreated {
		t.Fatalf("hold berdiri: %d %s", r.status, r.body)
	}
	if q := remainingQuota(t, b, ev.ID, ev.Standing); q != 8 {
		t.Fatalf("sisa kuota harus langsung 8, dapat %d", q)
	}
	if r := a.do(http.MethodPost, "/api/orders/"+o.ID+"/cancel", nil); r.status != http.StatusNoContent {
		t.Fatalf("batal: %d %s", r.status, r.body)
	}
	if q := remainingQuota(t, b, ev.ID, ev.Standing); q != 10 {
		t.Fatalf("setelah batal sisa kuota harus kembali 10, dapat %d", q)
	}
}

// Session di cache: logout, pencabutan petugas, dan verifikasi penyelenggara
// langsung berlaku walau session sudah tersimpan di Redis.
func TestSessionCacheRevocation(t *testing.T) {
	e := newEnv(t)
	buyer := e.session(e.user(domain.RoleBuyer))
	if r := buyer.get("/api/auth/session"); r.status != http.StatusOK {
		t.Fatalf("session pembeli: %d", r.status)
	}
	if !hasKeyPrefix(e.redis, "ztix:v1:session:") {
		t.Fatalf("session harus di-cache: %v", e.redis.Keys())
	}
	for _, k := range e.redis.Keys() {
		if v := mustGet(e.redis, k); strings.Contains(v, itPasswordPH) || strings.Contains(v, "PasswordHash\":\"p") {
			t.Fatalf("hash password tidak boleh ikut di-cache (kunci %s)", k)
		}
		if strings.Contains(k, buyer.cookie) {
			t.Fatalf("token session asli tidak boleh menjadi kunci Redis: %s", k)
		}
	}
	if r := buyer.do(http.MethodPost, "/api/auth/logout", map[string]any{}); r.status != http.StatusNoContent {
		t.Fatalf("logout: %d %s", r.status, r.body)
	}
	if r := buyer.get("/api/auth/session"); r.status != http.StatusUnauthorized {
		t.Fatalf("cookie setelah logout harus 401, dapat %d", r.status)
	}

	// Petugas yang dicabut dari event terakhirnya langsung keluar.
	ev := e.publishedEvent(eventOpts{})
	staffUser := e.user(domain.RoleCheckInStaff)
	if err := e.events.AddStaff(context.Background(), ev.Org.ID, ev.ID, staffUser.Email); err != nil {
		t.Fatal(err)
	}
	staff := e.session(staffUser)
	if r := staff.get("/api/checkin/events"); r.status != http.StatusOK {
		t.Fatalf("petugas: %d %s", r.status, r.body)
	}
	org := e.session(ev.Org)
	if r := org.do(http.MethodDelete, "/api/organizer/events/"+ev.ID+"/staff/"+staffUser.ID, nil); r.status != http.StatusNoContent {
		t.Fatalf("cabut petugas: %d %s", r.status, r.body)
	}
	if r := staff.get("/api/checkin/events"); r.status != http.StatusUnauthorized {
		t.Fatalf("session petugas yang dicabut harus 401, dapat %d", r.status)
	}

	// Penyelenggara yang baru diverifikasi tidak perlu menunggu cache habis.
	pending := e.user(domain.RoleOrganizer)
	if _, err := testDB.Exec(`UPDATE users SET verified = false WHERE id = $1`, pending.ID); err != nil {
		t.Fatal(err)
	}
	orgPending := e.session(pending)
	if r := orgPending.get("/api/organizer/events"); r.status != http.StatusForbidden {
		t.Fatalf("penyelenggara belum terverifikasi harus 403, dapat %d", r.status)
	}
	admin := e.session(e.user(domain.RoleAdmin))
	if r := admin.do(http.MethodPost, "/api/admin/organizers/"+pending.ID+"/verify", map[string]any{}); r.status != http.StatusNoContent {
		t.Fatalf("verifikasi: %d %s", r.status, r.body)
	}
	if r := orgPending.get("/api/organizer/events"); r.status != http.StatusOK {
		t.Fatalf("setelah diverifikasi harus 200, dapat %d", r.status)
	}
}

// Fail-open: Redis mati di tengah jalan tidak menghentikan penjualan.
func TestRedisDownFailsOpen(t *testing.T) {
	e := newEnv(t)
	ev := e.publishedEvent(eventOpts{})
	buyer := e.session(e.user(domain.RoleBuyer))
	_ = seatOf(t, buyer, ev.Seated, ev.Seats[0]) // isi cache
	e.redis.Close()

	if r := buyer.get("/api/events/" + ev.ID); r.status != http.StatusOK {
		t.Fatalf("detail event saat Redis mati: %d", r.status)
	}
	if _, r := buyer.createOrder(ev.Seated, domain.Selection{SeatIDs: ev.Seats[:1]}); r.status != http.StatusCreated {
		t.Fatalf("hold saat Redis mati: %d %s", r.status, r.body)
	}
	if st := seatOf(t, buyer, ev.Seated, ev.Seats[0]); st != domain.SeatHeld {
		t.Fatalf("saat Redis mati peta dibaca dari database, harus HELD, dapat %s", st)
	}
	if r := buyer.get("/api/auth/session"); r.status != http.StatusOK {
		t.Fatalf("session saat Redis mati: %d", r.status)
	}
}

// Rate limit login berlaku bersama untuk dua instance yang memakai Redis yang
// sama, sehingga penyerang tidak bisa menggandakan jatah dengan berpindah instance.
func TestRateLimitSharedAcrossInstances(t *testing.T) {
	mr := miniredis.RunT(t)
	a, b := newEnvOn(t, mr), newEnvOn(t, mr)
	login := map[string]string{"email": "tidak-ada@it.ztix.test", "password": "salah-salah-salah"}
	statuses := []int{}
	for i := range 6 {
		inst := a
		if i%2 == 1 {
			inst = b
		}
		statuses = append(statuses, inst.anon().do(http.MethodPost, "/api/auth/login", login).status)
	}
	for i, s := range statuses[:5] {
		if s == http.StatusTooManyRequests {
			t.Fatalf("permintaan %d belum boleh dibatasi: %v", i+1, statuses)
		}
	}
	if statuses[5] != http.StatusTooManyRequests {
		t.Fatalf("permintaan ke-6 dari dua instance harus 429 (burst 5 bersama), dapat %v", statuses)
	}
}

func hasKeyPrefix(mr *miniredis.Miniredis, prefix string) bool {
	for _, k := range mr.Keys() {
		if strings.HasPrefix(k, prefix) {
			return true
		}
	}
	return false
}

func mustGet(mr *miniredis.Miniredis, k string) string {
	v, err := mr.Get(k)
	if err != nil {
		return ""
	}
	return v
}
