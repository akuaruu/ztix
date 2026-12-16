package httpapi

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"

	"ztix/internal/config"
)

// Uji asap router: rute publik, readiness, proteksi login, dan fallback SPA.
// Service dibiarkan nil karena rute yang diuji tidak menyentuhnya.
func newTestAPI(cfg config.Config, ping func(context.Context) error) http.Handler {
	web := fstest.MapFS{
		"index.html":    {Data: []byte("<!doctype html><div id=root></div>")},
		"assets/app.js": {Data: []byte("console.log(1)")},
	}
	return New(Deps{Config: cfg, Log: slog.New(slog.NewTextHandler(io.Discard, nil)), Web: web, Ping: ping}).Handler()
}

func do(h http.Handler, method, path, body string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, path, strings.NewReader(body))
	if body != "" {
		r.Header.Set("Content-Type", "application/json")
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}

func TestRouterSmoke(t *testing.T) {
	h := newTestAPI(config.Config{Env: "development"}, nil)

	if w := do(h, "GET", "/healthz", ""); w.Code != 200 {
		t.Fatalf("/healthz: %d", w.Code)
	}
	if w := do(h, "GET", "/readyz", ""); w.Code != 200 {
		t.Fatalf("/readyz tanpa ping: %d", w.Code)
	}
	if w := do(h, "POST", "/api/orders", `{"zoneId":"z","selection":{"quantity":1}}`); w.Code != http.StatusUnauthorized {
		t.Fatalf("order tanpa login harus 401, dapat %d", w.Code)
	}
	for _, p := range []string{"/api/me/tickets", "/api/organizer/events", "/api/organizer/events/x",
		"/api/organizer/zones/x/seats", "/api/organizer/templates", "/api/admin/organizers",
		"/api/admin/events", "/api/admin/orders"} {
		if w := do(h, "GET", p, ""); w.Code != http.StatusUnauthorized {
			t.Fatalf("%s tanpa login harus 401, dapat %d", p, w.Code)
		}
	}
	if w := do(h, "GET", "/api/tidak-ada", ""); w.Code != http.StatusNotFound {
		t.Fatalf("endpoint API yang tidak ada harus 404 JSON, dapat %d", w.Code)
	}
	w := do(h, "GET", "/events/abc", "")
	if w.Code != 200 || !strings.Contains(w.Body.String(), `id=root`) {
		t.Fatalf("rute SPA harus melayani index.html, dapat %d", w.Code)
	}
	if w.Header().Get("Content-Security-Policy") == "" {
		t.Fatal("halaman HTML harus membawa CSP")
	}
	if w := do(h, "GET", "/assets/app.js", ""); !strings.Contains(w.Header().Get("Cache-Control"), "immutable") {
		t.Fatal("aset ber-hash harus di-cache lama")
	}
}

func TestReadyzFailsWhenDatabaseDown(t *testing.T) {
	h := newTestAPI(config.Config{}, func(context.Context) error { return errors.New("down") })
	if w := do(h, "GET", "/readyz", ""); w.Code != http.StatusServiceUnavailable {
		t.Fatalf("readyz harus 503 saat database mati, dapat %d", w.Code)
	}
}

// Simulasi pembayaran sudah dihapus. Di development pembayaran disimulasikan
// lewat mode test Xendit, sehingga tidak ada jalur pintas di server mana pun.
func TestNoPaymentSimulationEndpoint(t *testing.T) {
	for _, env := range []string{"development", "production"} {
		h := newTestAPI(config.Config{Env: env, CookieSecure: true}, nil)
		if w := do(h, "POST", "/api/dev/orders/x/simulate-payment", `{"status":"settlement"}`); w.Code != http.StatusNotFound {
			t.Fatalf("%s: endpoint simulasi tidak boleh ada, dapat %d", env, w.Code)
		}
	}
}
