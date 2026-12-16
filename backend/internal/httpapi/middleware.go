package httpapi

import (
	"context"
	"crypto/subtle"
	"net"
	"net/http"
	"runtime/debug"
	"strings"
	"sync"
	"time"

	"ztix/internal/domain"
	"ztix/internal/idgen"
)

type ctxKey int

const (
	ctxRequestID ctxKey = iota
	ctxUser
	ctxCSRF
)

func userFrom(ctx context.Context) (domain.User, bool) {
	u, ok := ctx.Value(ctxUser).(domain.User)
	return u, ok
}

// chain menerapkan middleware dari luar ke dalam sesuai urutan argumen.
func chain(h http.Handler, mws ...func(http.Handler) http.Handler) http.Handler {
	for i := len(mws) - 1; i >= 0; i-- {
		h = mws[i](h)
	}
	return h
}

// ---------- Request ID, logging, recover ----------

type statusRecorder struct {
	http.ResponseWriter
	status int
}

func (s *statusRecorder) WriteHeader(code int) { s.status = code; s.ResponseWriter.WriteHeader(code) }

func (a *API) requestLog(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		id := idgen.Token(9)
		w.Header().Set("X-Request-ID", id)
		ctx := context.WithValue(r.Context(), ctxRequestID, id)
		rec := &statusRecorder{ResponseWriter: w, status: 200}
		start := time.Now()
		defer func() {
			if p := recover(); p != nil {
				a.log.Error("panic", "request_id", id, "panic", p, "stack", string(debug.Stack()))
				http.Error(rec, `{"error":"INTERNAL"}`, http.StatusInternalServerError)
			}
			// Query string dan body TIDAK dicatat agar token/data pribadi tidak masuk log.
			a.log.Info("http", "request_id", id, "method", r.Method, "path", r.URL.Path,
				"status", rec.status, "dur_ms", time.Since(start).Milliseconds())
		}()
		next.ServeHTTP(rec, r.WithContext(ctx))
	})
}

// ---------- Header keamanan ----------

func (a *API) securityHeaders(next http.Handler) http.Handler {
	csp := strings.Join([]string{
		"default-src 'self'",
		"script-src 'self'",
		"style-src 'self'",
		"img-src 'self' data: https://api.xendit.co",
		"connect-src 'self'",
		"object-src 'none'",
		"base-uri 'self'",
		"form-action 'self'",
		"frame-ancestors 'none'",
	}, "; ")
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("Content-Security-Policy", csp)
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Referrer-Policy", "strict-origin-when-cross-origin")
		h.Set("X-Frame-Options", "DENY")
		h.Set("Permissions-Policy", "camera=(self), microphone=(), geolocation=()")
		h.Set("Cross-Origin-Opener-Policy", "same-origin")
		if a.cfg.CookieSecure {
			h.Set("Strict-Transport-Security", "max-age=31536000; includeSubDomains")
		}
		if strings.HasPrefix(r.URL.Path, "/api/") {
			h.Set("Cache-Control", "no-store")
		}
		next.ServeHTTP(w, r)
	})
}

// ---------- Session dan CSRF ----------

func (a *API) cookieName() string {
	if a.cfg.CookieSecure {
		return "__Host-ztix_session" // prefix __Host- memaksa Secure, Path=/, tanpa Domain
	}
	return "ztix_session"
}

// loadSession membaca cookie dan memasang user ke context bila session sah.
func (a *API) loadSession(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		c, err := r.Cookie(a.cookieName())
		if err == nil && c.Value != "" {
			if u, csrf, err := a.auth.Authenticate(r.Context(), c.Value); err == nil {
				ctx := context.WithValue(r.Context(), ctxUser, u)
				ctx = context.WithValue(ctx, ctxCSRF, csrf)
				r = r.WithContext(ctx)
			}
		}
		next.ServeHTTP(w, r)
	})
}

func isUnsafe(m string) bool {
	return m == http.MethodPost || m == http.MethodPut || m == http.MethodPatch || m == http.MethodDelete
}

// csrf: setiap request yang mengubah data dari pengguna yang login wajib membawa
// header X-CSRF-Token yang sama dengan token session (synchronizer token).
// Semua request API yang mengubah data juga wajib Content-Type application/json.
func (a *API) csrf(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if isUnsafe(r.Method) {
			if ct := r.Header.Get("Content-Type"); !strings.HasPrefix(ct, "application/json") {
				writeErr(w, http.StatusUnsupportedMediaType, "UNSUPPORTED_MEDIA_TYPE", "Content-Type harus application/json")
				return
			}
			if want, ok := r.Context().Value(ctxCSRF).(string); ok {
				got := r.Header.Get("X-CSRF-Token")
				if subtle.ConstantTimeCompare([]byte(want), []byte(got)) != 1 {
					writeErr(w, http.StatusForbidden, "CSRF", "token CSRF tidak valid")
					return
				}
			}
		}
		next.ServeHTTP(w, r)
	})
}

func (a *API) requireUser(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if _, ok := userFrom(r.Context()); !ok {
			writeErr(w, http.StatusUnauthorized, "UNAUTHENTICATED", "silakan login")
			return
		}
		next(w, r)
	}
}

func (a *API) requireRole(role domain.Role, next http.HandlerFunc) http.HandlerFunc {
	return a.requireUser(func(w http.ResponseWriter, r *http.Request) {
		u, _ := userFrom(r.Context())
		if u.Role != role {
			writeErr(w, http.StatusForbidden, "FORBIDDEN", "akses ditolak")
			return
		}
		if role == domain.RoleOrganizer && !u.Verified {
			writeErr(w, http.StatusForbidden, "ORGANIZER_NOT_VERIFIED", "akun penyelenggara belum diverifikasi admin")
			return
		}
		next(w, r)
	})
}

// ---------- Rate limit (token bucket per kunci) ----------
// Bila Redis dikonfigurasi, bucket disimpan di Redis (SharedLimiter) sehingga
// batasnya berlaku untuk semua instance. Bucket di memori dipakai bila Redis
// tidak dikonfigurasi atau sedang bermasalah (fail-open ke batas per instance,
// bukan tanpa batas).

// SharedLimiter diimplementasikan cache.Redis.
type SharedLimiter interface {
	Allow(ctx context.Context, name, key string, perSecond float64, burst int) (bool, error)
}

type bucket struct {
	tokens float64
	last   time.Time
}

type RateLimiter struct {
	mu      sync.Mutex
	buckets map[string]*bucket
	rate    float64 // token per detik
	burst   float64

	name   string        // nama bucket di Redis, misalnya "auth"
	shared SharedLimiter // nil berarti hanya di memori
}

// share memasang limiter bersama. Dipanggil sekali saat API dibuat.
func (rl *RateLimiter) share(name string, s SharedLimiter) *RateLimiter {
	rl.name, rl.shared = name, s
	return rl
}

// check memakai bucket bersama di Redis bila ada, lalu bucket lokal bila
// Redis gagal menjawab.
func (rl *RateLimiter) check(ctx context.Context, key string) bool {
	if rl.shared != nil {
		ok, err := rl.shared.Allow(ctx, rl.name, key, rl.rate, int(rl.burst))
		if err == nil {
			return ok
		}
	}
	return rl.Allow(key)
}

func NewRateLimiter(perMinute, burst int) *RateLimiter {
	return newRateLimiter(float64(perMinute)/60, burst)
}

// NewHourlyRateLimiter untuk aksi yang jarang tetapi berisiko bila dipakai
// massal, misalnya pembuatan akun petugas.
func NewHourlyRateLimiter(perHour, burst int) *RateLimiter {
	return newRateLimiter(float64(perHour)/3600, burst)
}

func newRateLimiter(perSecond float64, burst int) *RateLimiter {
	rl := &RateLimiter{buckets: map[string]*bucket{}, rate: perSecond, burst: float64(burst)}
	go rl.gc()
	return rl
}

func (rl *RateLimiter) Allow(key string) bool {
	rl.mu.Lock()
	defer rl.mu.Unlock()
	now := time.Now()
	b, ok := rl.buckets[key]
	if !ok {
		b = &bucket{tokens: rl.burst, last: now}
		rl.buckets[key] = b
	}
	b.tokens = min(rl.burst, b.tokens+now.Sub(b.last).Seconds()*rl.rate)
	b.last = now
	if b.tokens < 1 {
		return false
	}
	b.tokens--
	return true
}

func (rl *RateLimiter) gc() {
	for range time.Tick(5 * time.Minute) {
		rl.mu.Lock()
		rl.sweep(time.Now())
		rl.mu.Unlock()
	}
}

// sweep hanya membuang bucket yang sudah terisi penuh kembali. Bucket yang
// masih kosong disimpan, agar limiter per jam tidak ter-reset hanya karena
// kuncinya diam beberapa menit. Pemanggil memegang rl.mu.
func (rl *RateLimiter) sweep(now time.Time) {
	for k, b := range rl.buckets {
		if b.tokens+now.Sub(b.last).Seconds()*rl.rate >= rl.burst {
			delete(rl.buckets, k)
		}
	}
}

func (a *API) clientIP(r *http.Request) string {
	// Hanya dipakai bila aplikasi berada di belakang SATU reverse proxy tepercaya.
	// Ambil entri PALING KANAN: entri itu ditambahkan proxy kita sendiri, sedangkan
	// entri di kiri bisa dikarang klien untuk mengakali rate limit.
	if a.cfg.TrustedProxyHeader != "" {
		if v := r.Header.Get(a.cfg.TrustedProxyHeader); v != "" {
			parts := strings.Split(v, ",")
			return strings.TrimSpace(parts[len(parts)-1])
		}
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}

func (a *API) limit(rl *RateLimiter, byUser bool, next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		key := "ip:" + a.clientIP(r)
		if u, ok := userFrom(r.Context()); ok && byUser {
			key = "user:" + u.ID
		}
		if !rl.check(r.Context(), key) {
			w.Header().Set("Retry-After", "10")
			writeErr(w, http.StatusTooManyRequests, "RATE_LIMITED", "terlalu banyak permintaan, coba lagi sebentar")
			return
		}
		next(w, r)
	}
}
