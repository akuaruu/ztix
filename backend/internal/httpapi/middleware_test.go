package httpapi

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"ztix/internal/config"
)

func TestClientIPIgnoresSpoofedForwardedFor(t *testing.T) {
	a := &API{cfg: config.Config{TrustedProxyHeader: "X-Forwarded-For"}}
	r := httptest.NewRequest("GET", "/", nil)
	r.RemoteAddr = "10.0.0.2:4000"
	// Klien mengarang "1.2.3.4", proxy tepercaya menambahkan IP asli di kanan.
	r.Header.Set("X-Forwarded-For", "1.2.3.4, 203.0.113.9")
	if got := a.clientIP(r); got != "203.0.113.9" {
		t.Fatalf("dapat %s, ingin 203.0.113.9", got)
	}
	b := &API{cfg: config.Config{}}
	if got := b.clientIP(r); got != "10.0.0.2" {
		t.Fatalf("tanpa proxy tepercaya header harus diabaikan, dapat %s", got)
	}
}

func TestRateLimiterBlocksBurst(t *testing.T) {
	rl := NewRateLimiter(10, 3)
	for i := 0; i < 3; i++ {
		if !rl.Allow("ip") {
			t.Fatalf("permintaan ke-%d seharusnya lolos", i+1)
		}
	}
	if rl.Allow("ip") {
		t.Fatal("permintaan ke-4 seharusnya ditolak")
	}
	if !rl.Allow("ip-lain") {
		t.Fatal("kunci lain tidak boleh terdampak")
	}
}

type fakeShared struct {
	allow bool
	err   error
	calls []string
}

func (f *fakeShared) Allow(_ context.Context, name, key string, perSecond float64, burst int) (bool, error) {
	f.calls = append(f.calls, name+"|"+key)
	return f.allow, f.err
}

// Rate limit bersama: keputusan Redis dipakai bila ada, dan bila Redis galat
// limiter jatuh ke bucket lokal (tetap dibatasi, bukan dibiarkan tanpa batas).
func TestRateLimiterUsesSharedThenFallsBack(t *testing.T) {
	ctx := context.Background()
	shared := &fakeShared{allow: false}
	rl := NewRateLimiter(10, 2).share("auth", shared)
	if rl.check(ctx, "ip:1") {
		t.Fatal("penolakan dari Redis harus dipatuhi")
	}
	if len(shared.calls) != 1 || shared.calls[0] != "auth|ip:1" {
		t.Fatalf("Redis harus ditanya dengan nama limiter: %v", shared.calls)
	}
	shared.err = context.DeadlineExceeded
	for i := 0; i < 2; i++ {
		if !rl.check(ctx, "ip:1") {
			t.Fatalf("Redis galat: permintaan ke-%d harus dinilai bucket lokal dan lolos", i+1)
		}
	}
	if rl.check(ctx, "ip:1") {
		t.Fatal("Redis galat: bucket lokal tetap harus membatasi")
	}
}

func TestCSRFRejectsMissingTokenAndForm(t *testing.T) {
	a := &API{}
	ok := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(204) })
	h := a.csrf(ok)

	send := func(ct, token string) int {
		r := httptest.NewRequest("POST", "/api/orders", strings.NewReader("{}"))
		r = r.WithContext(context.WithValue(r.Context(), ctxCSRF, "rahasia"))
		if ct != "" {
			r.Header.Set("Content-Type", ct)
		}
		if token != "" {
			r.Header.Set("X-CSRF-Token", token)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w.Code
	}
	if c := send("application/x-www-form-urlencoded", "rahasia"); c != http.StatusUnsupportedMediaType {
		t.Fatalf("form lintas situs harus ditolak, dapat %d", c)
	}
	if c := send("application/json", ""); c != http.StatusForbidden {
		t.Fatalf("tanpa token harus 403, dapat %d", c)
	}
	if c := send("application/json", "rahasia"); c != 204 {
		t.Fatalf("token benar harus lolos, dapat %d", c)
	}
}

func TestSecurityHeaders(t *testing.T) {
	a := &API{cfg: config.Config{CookieSecure: true}}
	h := a.securityHeaders(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest("GET", "/api/events", nil))
	for _, k := range []string{"Content-Security-Policy", "X-Content-Type-Options", "Strict-Transport-Security", "Referrer-Policy"} {
		if w.Header().Get(k) == "" {
			t.Errorf("header %s tidak dipasang", k)
		}
	}
	if !strings.Contains(w.Header().Get("Content-Security-Policy"), "frame-ancestors 'none'") {
		t.Error("CSP harus mencegah clickjacking")
	}
	if w.Header().Get("Cache-Control") != "no-store" {
		t.Error("respons API tidak boleh di-cache")
	}
}
