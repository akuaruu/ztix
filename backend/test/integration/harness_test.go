package integration

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"

	"ztix/internal/app"
	"ztix/internal/cache"
	"ztix/internal/config"
	"ztix/internal/domain"
	"ztix/internal/event"
	"ztix/internal/idgen"
	"ztix/internal/payment"
	"ztix/internal/store/postgres"
)

const webhookToken = "integrasi-callback-token"

// fakeGateway menggantikan Xendit. Ia hanya membuat instruksi bayar; pelunasan
// tetap harus lewat POST /api/webhooks/payment dengan x-callback-token yang benar.
type fakeGateway struct {
	mu    sync.Mutex
	calls []payment.ChargeRequest
	// delay meniru waktu tunggu jaringan ke Xendit, agar checkout paralel
	// benar-benar tumpang tindih.
	delay time.Duration
}

func (g *fakeGateway) Charge(_ context.Context, req payment.ChargeRequest) (payment.ChargeResult, error) {
	time.Sleep(g.delay)
	g.mu.Lock()
	defer g.mu.Unlock()
	g.calls = append(g.calls, req)
	return payment.ChargeResult{
		GatewayRef: fmt.Sprintf("pr-it-%d", len(g.calls)),
		Instruction: domain.PaymentInstruction{
			Method: req.Method, Bank: "BCA", VANumber: "8808" + strings.Repeat("0", 8),
			Amount: req.Amount, ExpiresAt: time.Now().Add(time.Duration(req.ExpiryMinutes) * time.Minute),
		},
	}, nil
}

func (g *fakeGateway) count() int {
	g.mu.Lock()
	defer g.mu.Unlock()
	return len(g.calls)
}

// memBucket menggantikan bucket Supabase Storage. Isinya bisa diperiksa test
// untuk memastikan objek lama ikut dihapus saat gambar diganti.
type memBucket struct {
	mu   sync.Mutex
	objs map[string][]byte
	ct   map[string]string
}

func newMemBucket() *memBucket {
	return &memBucket{objs: map[string][]byte{}, ct: map[string]string{}}
}

func (b *memBucket) Put(_ context.Context, key, contentType string, data []byte) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.objs[key] = append([]byte(nil), data...)
	b.ct[key] = contentType
	return nil
}

func (b *memBucket) Get(_ context.Context, key string) ([]byte, string, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	d, ok := b.objs[key]
	if !ok {
		return nil, "", domain.ErrNotFound
	}
	return d, b.ct[key], nil
}

func (b *memBucket) Delete(_ context.Context, key string) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	delete(b.objs, key)
	return nil
}

func (b *memBucket) keys() []string {
	b.mu.Lock()
	defer b.mu.Unlock()
	out := make([]string, 0, len(b.objs))
	for k := range b.objs {
		out = append(out, k)
	}
	return out
}

// env adalah satu instance aplikasi lengkap (app.Wire) di atas database test.
// Setiap test membuat env sendiri sehingga rate limiter tidak saling memengaruhi.
type env struct {
	t        *testing.T
	srv      *httptest.Server
	comps    app.Components
	gateway  *fakeGateway
	db       *postgres.DB
	events   *event.Service
	banners  *memBucket
	venueMap *memBucket
	// redis adalah Redis tiruan di memori. Semua test berjalan dengan cache
	// aktif, sehingga seluruh suite ikut memastikan cache tidak mengubah hasil.
	redis *miniredis.Miniredis
}

func newEnv(t *testing.T) *env {
	t.Helper()
	return newEnvOn(t, miniredis.RunT(t))
}

// newEnvOn membuat instance aplikasi yang memakai Redis mr. Dua env dengan mr
// yang sama meniru dua instance di belakang load balancer.
func newEnvOn(t *testing.T, mr *miniredis.Miniredis) *env {
	t.Helper()
	rc, err := cache.NewRedis(cache.RedisConfig{URL: "redis://" + mr.Addr() + "/0", KeyPrefix: "ztix:"})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = rc.Close() })
	cfg := config.Config{
		Env: "development", HTTPAddr: "127.0.0.1:0", PublicBaseURL: "http://localhost",
		SessionTTL: time.Hour, ServiceFeeFlat: 5_000, XenditWebhookToken: webhookToken,
		HoldSweepInterval: 30 * time.Second,
	}
	gw := &fakeGateway{}
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	banners, venueMap := newMemBucket(), newMemBucket()
	comps := app.Wire(cfg, testDB, log, gw, map[event.MediaKind]event.ObjectStore{
		event.MediaBanner: banners, event.MediaVenueMap: venueMap,
	}, rc)
	srv := httptest.NewServer(comps.Handler)
	t.Cleanup(srv.Close)
	db := postgres.New(testDB)
	// Service untuk menyiapkan data memakai cache yang sama dengan aplikasi,
	// agar perubahannya ikut menghapus cache seperti di produksi.
	events := event.NewService(postgres.NewCatalogRepository(db), db)
	events.UseCache(comps.Cache)
	return &env{t: t, srv: srv, comps: comps, gateway: gw, db: db,
		events: events, banners: banners, venueMap: venueMap, redis: mr}
}

// ---------- Akun dan session ----------

func (e *env) user(role domain.Role) domain.User {
	e.t.Helper()
	id := idgen.UUID()
	u := domain.User{ID: id, Name: "IT " + string(role) + " " + id[:8], Email: strings.ToLower(string(role)) + "-" + id[:8] + "@it.ztix.test",
		Role: role, PasswordHash: itPasswordPH, Verified: true}
	if err := postgres.NewUserRepository(e.db).CreateUser(context.Background(), u); err != nil {
		e.t.Fatalf("buat user %s: %v", role, err)
	}
	return u
}

// session membuat session langsung di tabel sessions dengan format yang sama
// dengan auth.Service (token acak, disimpan sebagai SHA-256). Dipakai untuk
// banyak pembeli sekaligus agar test tidak menunggu PBKDF2 berulang kali.
// Jalur login HTTP diuji sendiri di TestPurchaseFlowPaidOnlyThroughWebhook.
func (e *env) session(u domain.User) *client {
	e.t.Helper()
	tok := make([]byte, 32)
	csrf := make([]byte, 16)
	_, _ = rand.Read(tok)
	_, _ = rand.Read(csrf)
	token := hex.EncodeToString(tok)
	h := sha256.Sum256([]byte(token))
	if _, err := testDB.Exec(`INSERT INTO sessions (token_hash, user_id, csrf_token, expires_at) VALUES ($1,$2,$3,$4)`,
		h[:], u.ID, hex.EncodeToString(csrf), time.Now().Add(time.Hour)); err != nil {
		e.t.Fatalf("buat session: %v", err)
	}
	return &client{e: e, cookie: token, csrf: hex.EncodeToString(csrf), user: u}
}

func (e *env) anon() *client { return &client{e: e} }

// ---------- Klien HTTP ----------

type client struct {
	e      *env
	cookie string
	csrf   string
	user   domain.User
}

type response struct {
	status int
	header http.Header
	body   []byte
}

func (r response) json(t *testing.T, out any) {
	t.Helper()
	if err := json.Unmarshal(r.body, out); err != nil {
		t.Fatalf("respons bukan JSON yang diharapkan (%d): %v\n%s", r.status, err, r.body)
	}
}

func (r response) errorCode(t *testing.T) string {
	t.Helper()
	var b struct {
		Error string `json:"error"`
	}
	_ = json.Unmarshal(r.body, &b)
	return b.Error
}

// do aman dipanggil dari banyak goroutine: kegagalan transport dicatat dengan
// Errorf (bukan Fatal) dan dikembalikan sebagai status 0.
func (c *client) do(method, path string, body any, headers ...string) response {
	c.e.t.Helper()
	var rd io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			c.e.t.Errorf("marshal body: %v", err)
			return response{}
		}
		rd = bytes.NewReader(b)
	}
	req, err := http.NewRequest(method, c.e.srv.URL+path, rd)
	if err != nil {
		c.e.t.Errorf("request: %v", err)
		return response{}
	}
	if method != http.MethodGet {
		req.Header.Set("Content-Type", "application/json")
		if c.csrf != "" {
			req.Header.Set("X-CSRF-Token", c.csrf)
		}
	}
	if c.cookie != "" {
		req.AddCookie(&http.Cookie{Name: "ztix_session", Value: c.cookie})
	}
	for i := 0; i+1 < len(headers); i += 2 {
		req.Header.Set(headers[i], headers[i+1])
	}
	res, err := c.e.srv.Client().Do(req)
	if err != nil {
		c.e.t.Errorf("%s %s: %v", method, path, err)
		return response{}
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(res.Body)
	return response{status: res.StatusCode, header: res.Header, body: b}
}

func (c *client) get(path string) response { return c.do(http.MethodGet, path, nil) }

// ---------- Event ----------

type eventFixture struct {
	ID       string
	Seated   string
	Standing string
	Seats    []string // urut baris lalu kolom
	Org      domain.User
}

type eventOpts struct {
	standingCapacity int
	draft            bool
}

// publishedEvent membuat event lewat event.Service (jalur yang sama dengan
// halaman penyelenggara), lalu menyetujuinya sebagai admin.
func (e *env) publishedEvent(opts eventOpts) eventFixture {
	e.t.Helper()
	ctx := context.Background()
	org := e.user(domain.RoleOrganizer)
	now := time.Now()
	ev, err := e.events.CreateEvent(ctx, org.ID, event.EventInput{
		Title: "Event Integrasi " + org.ID[:8], VenueName: "Aula Integrasi",
		StartAt: now.Add(30 * 24 * time.Hour), SalesStart: now.Add(-time.Hour), SalesEnd: now.Add(20 * 24 * time.Hour),
		MaxTicketsPerOrder: 4, HoldMinutes: 15, VenueCapacity: 100_000,
	})
	if err != nil {
		e.t.Fatalf("buat event: %v", err)
	}
	seated, err := e.events.AddSeatedZone(ctx, org.ID, ev.ID, event.SeatedZoneInput{
		Name: "Tribun", PriceRegular: 100_000, PriceVIP: 250_000,
		Layout: event.LayoutInput{Cells: []string{"VV.VV", "RR.RR"}},
	})
	if err != nil {
		e.t.Fatalf("zona kursi: %v", err)
	}
	capacity := opts.standingCapacity
	if capacity == 0 {
		capacity = 50
	}
	standing, err := e.events.AddStandingZone(ctx, org.ID, ev.ID, event.StandingZoneInput{Name: "Festival", Capacity: capacity, Price: 75_000})
	if err != nil {
		e.t.Fatalf("zona berdiri: %v", err)
	}
	f := eventFixture{ID: ev.ID, Seated: seated.ID, Standing: standing.ID, Org: org}
	rows, err := testDB.Query(`SELECT id FROM seats WHERE zone_id = $1 ORDER BY grid_row, grid_col`, seated.ID)
	if err != nil {
		e.t.Fatal(err)
	}
	defer rows.Close()
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			e.t.Fatal(err)
		}
		f.Seats = append(f.Seats, id)
	}
	if opts.draft {
		return f
	}
	if err := e.events.SubmitForReview(ctx, org.ID, ev.ID); err != nil {
		e.t.Fatalf("ajukan event: %v", err)
	}
	admin := e.user(domain.RoleAdmin)
	if err := e.events.Review(ctx, admin.ID, ev.ID, true); err != nil {
		e.t.Fatalf("setujui event: %v", err)
	}
	return f
}

// ---------- Order dan pembayaran ----------

type orderBody struct {
	ID            string             `json:"id"`
	Code          string             `json:"code"`
	Status        domain.OrderStatus `json:"status"`
	Total         int64              `json:"total"`
	HoldExpiresAt time.Time          `json:"holdExpiresAt"`
}

func (c *client) createOrder(zoneID string, sel domain.Selection) (orderBody, response) {
	c.e.t.Helper()
	r := c.do(http.MethodPost, "/api/orders", map[string]any{"zoneId": zoneID, "selection": sel})
	var o orderBody
	if r.status == http.StatusCreated {
		r.json(c.e.t, &o)
	}
	return o, r
}

func (c *client) checkout(orderID string) response {
	return c.do(http.MethodPost, "/api/orders/"+orderID+"/checkout", map[string]any{
		"contact": map[string]string{"name": "Pembeli Integrasi", "email": "pembeli@it.ztix.test", "phone": "081234567890"},
		"method":  "BCA_VA",
	})
}

func webhookBody(event, code string, amount int64, status string) map[string]any {
	return map[string]any{
		"event": event,
		"data": map[string]any{
			"payment_id": "py-it", "payment_request_id": "pr-it", "reference_id": code,
			"currency": "IDR", "request_amount": amount, "status": status,
			"captures": []map[string]any{{"capture_amount": amount}},
		},
	}
}

func (e *env) webhook(token string, body any) response {
	return e.anon().do(http.MethodPost, "/api/webhooks/payment", body, "x-callback-token", token)
}

func scalar[T any](t *testing.T, q string, args ...any) T {
	t.Helper()
	var v T
	if err := testDB.QueryRow(q, args...).Scan(&v); err != nil {
		t.Fatalf("%s: %v", q, err)
	}
	return v
}

// parallel menjalankan fn sebanyak n kali serentak dan menunggu semuanya selesai.
func parallel(n int, fn func(i int)) {
	var wg sync.WaitGroup
	start := make(chan struct{})
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			<-start
			fn(i)
		}(i)
	}
	close(start)
	wg.Wait()
}
