// Package httpapi: router, middleware, dan handler HTTP ZTix.
// Endpoint mengikuti bagian 8.4 laporan UTS (POST /orders -> createOrder, dst.).
package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"ztix/internal/admin"
	"ztix/internal/auth"
	"ztix/internal/config"
	"ztix/internal/domain"
	"ztix/internal/event"
	"ztix/internal/monitor"
	"ztix/internal/order"
	"ztix/internal/payment"
	"ztix/internal/staff"
	"ztix/internal/ticket"
)

type OrderPayments interface {
	LatestInstruction(ctx context.Context, orderID string) (domain.PaymentInstruction, error)
}

type OrganizerVerifier interface {
	VerifyOrganizer(ctx context.Context, adminID, organizerID string) error
}

type API struct {
	cfg      config.Config
	log      *slog.Logger
	auth     *auth.Service
	events   *event.Service
	orders   *order.Service
	payments *payment.Service
	payRepo  OrderPayments
	tickets  *ticket.Service
	checkins *ticket.CheckInService
	verifier OrganizerVerifier
	admin    *admin.Service
	monitor  *monitor.Service
	staff    *staff.Service
	web      fs.FS
	ping     func(ctx context.Context) error
	google   *googleOAuth

	authLimiter  *RateLimiter
	orderLimiter *RateLimiter
	scanLimiter  *RateLimiter
	staffLimiter *RateLimiter
}

type Deps struct {
	Config   config.Config
	Log      *slog.Logger
	Auth     *auth.Service
	Events   *event.Service
	Orders   *order.Service
	Payments *payment.Service
	PayRepo  OrderPayments
	Tickets  *ticket.Service
	CheckIns *ticket.CheckInService
	Verifier OrganizerVerifier
	Admin    *admin.Service
	Monitor  *monitor.Service
	Staff    *staff.Service
	Web      fs.FS
	// Ping memeriksa koneksi database untuk /readyz. Boleh nil (selalu siap).
	// Redis sengaja tidak ikut diperiksa: aplikasi tetap melayani tanpa Redis.
	Ping func(ctx context.Context) error
	// Limiter menyimpan bucket rate limit di Redis agar berlaku untuk semua
	// instance. Boleh nil (bucket di memori per instance).
	Limiter SharedLimiter
}

func New(d Deps) *API {
	return &API{
		cfg: d.Config, log: d.Log, auth: d.Auth, events: d.Events, orders: d.Orders,
		payments: d.Payments, payRepo: d.PayRepo, tickets: d.Tickets, checkins: d.CheckIns,
		verifier: d.Verifier, admin: d.Admin, monitor: d.Monitor, staff: d.Staff, web: d.Web, ping: d.Ping,
		google: newGoogleOAuth(&http.Client{
			Timeout: 10 * time.Second,
			CheckRedirect: func(_ *http.Request, _ []*http.Request) error {
				return http.ErrUseLastResponse
			},
		}),
		authLimiter:  NewRateLimiter(10, 5).share("auth", d.Limiter),   // login/daftar: 10 per menit per IP
		orderLimiter: NewRateLimiter(20, 5).share("order", d.Limiter),  // buat order: 20 per menit per user
		scanLimiter:  NewRateLimiter(120, 30).share("scan", d.Limiter), // check-in: cukup untuk antrean pintu masuk
		// Akun petugas: 20 per jam per penyelenggara, agar fitur ini tidak
		// dipakai membuat akun massal.
		staffLimiter: NewHourlyRateLimiter(20, 20).share("staff", d.Limiter),
	}
}

func (a *API) Handler() http.Handler {
	mux := http.NewServeMux()
	// /healthz = proses hidup (liveness). /readyz = siap melayani, termasuk database (readiness).
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) { writeJSON(w, 200, map[string]string{"status": "ok"}) })
	mux.HandleFunc("GET /readyz", func(w http.ResponseWriter, r *http.Request) {
		if a.ping != nil {
			ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
			defer cancel()
			if err := a.ping(ctx); err != nil {
				a.log.Warn("readiness gagal", "err", err)
				writeErr(w, http.StatusServiceUnavailable, "NOT_READY", "database tidak bisa dihubungi")
				return
			}
		}
		writeJSON(w, 200, map[string]string{"status": "ready"})
	})

	// Auth (FR-01)
	mux.HandleFunc("POST /api/auth/register", a.limit(a.authLimiter, false, a.register))
	mux.HandleFunc("POST /api/auth/login", a.limit(a.authLimiter, false, a.login))
	mux.HandleFunc("GET /api/auth/google/start", a.limit(a.authLimiter, false, a.googleStart))
	mux.HandleFunc("GET /api/auth/google/callback", a.limit(a.authLimiter, false, a.googleCallback))
	mux.HandleFunc("POST /api/auth/logout", a.requireUser(a.logout))
	mux.HandleFunc("GET /api/auth/session", a.requireUser(a.session))

	// Katalog publik (FR-06, FR-07)
	mux.HandleFunc("GET /api/events", a.listEvents)
	mux.HandleFunc("GET /api/events/{id}", a.getEvent)
	mux.HandleFunc("GET /api/events/{id}/banner", a.eventMedia(event.MediaBanner))
	mux.HandleFunc("GET /api/events/{id}/venue-map", a.eventMedia(event.MediaVenueMap))
	mux.HandleFunc("GET /api/zones/{id}/seats", a.seatMap)

	// Pembelian tiket (UC-07)
	mux.HandleFunc("POST /api/orders", a.requireRole(domain.RoleBuyer, a.limit(a.orderLimiter, true, a.createOrder)))
	mux.HandleFunc("GET /api/orders/{id}", a.requireRole(domain.RoleBuyer, a.getOrder))
	mux.HandleFunc("POST /api/orders/{id}/checkout", a.requireRole(domain.RoleBuyer, a.checkout))
	mux.HandleFunc("GET /api/orders/{id}/payment", a.requireRole(domain.RoleBuyer, a.paymentInstruction))
	mux.HandleFunc("POST /api/orders/{id}/cancel", a.requireRole(domain.RoleBuyer, a.cancelOrder))
	mux.HandleFunc("GET /api/me/tickets", a.requireRole(domain.RoleBuyer, a.myTickets))
	mux.HandleFunc("GET /api/me/orders", a.requireRole(domain.RoleBuyer, a.myOrders))

	// Notifikasi payment gateway (SEQ-22). Tanpa session; keaslian dicek lewat signature.
	mux.HandleFunc("POST /api/webhooks/payment", a.paymentWebhook)

	// Check-in (UC-13)
	mux.HandleFunc("POST /api/checkin", a.requireRole(domain.RoleCheckInStaff, a.limit(a.scanLimiter, true, a.checkIn)))
	mux.HandleFunc("GET /api/checkin/events", a.requireRole(domain.RoleCheckInStaff, a.staffEvents))

	// Penyelenggara (FR-03, FR-04, FR-05, FR-15)
	mux.HandleFunc("GET /api/organizer/events", a.requireRole(domain.RoleOrganizer, a.listMyEvents))
	mux.HandleFunc("POST /api/organizer/events", a.requireRole(domain.RoleOrganizer, a.createEvent))
	mux.HandleFunc("GET /api/organizer/events/{id}", a.requireRole(domain.RoleOrganizer, a.getMyEvent))
	mux.HandleFunc("GET /api/organizer/zones/{zoneId}/seats", a.requireRole(domain.RoleOrganizer, a.mySeatMap))
	mux.HandleFunc("POST /api/organizer/events/{id}/zones/seated", a.requireRole(domain.RoleOrganizer, a.addSeatedZone))
	mux.HandleFunc("POST /api/organizer/events/{id}/zones/standing", a.requireRole(domain.RoleOrganizer, a.addStandingZone))
	mux.HandleFunc("POST /api/organizer/events/{id}/submit", a.requireRole(domain.RoleOrganizer, a.submitEvent))
	mux.HandleFunc("PUT /api/organizer/events/{id}/banner", a.requireRole(domain.RoleOrganizer, a.setEventMedia(event.MediaBanner)))
	mux.HandleFunc("DELETE /api/organizer/events/{id}/banner", a.requireRole(domain.RoleOrganizer, a.deleteEventMedia(event.MediaBanner)))
	mux.HandleFunc("PUT /api/organizer/events/{id}/venue-map", a.requireRole(domain.RoleOrganizer, a.setEventMedia(event.MediaVenueMap)))
	mux.HandleFunc("DELETE /api/organizer/events/{id}/venue-map", a.requireRole(domain.RoleOrganizer, a.deleteEventMedia(event.MediaVenueMap)))
	mux.HandleFunc("POST /api/organizer/events/{id}/staff", a.requireRole(domain.RoleOrganizer, a.addStaff))
	mux.HandleFunc("GET /api/organizer/events/{id}/staff", a.requireRole(domain.RoleOrganizer, a.listStaff))
	mux.HandleFunc("POST /api/organizer/events/{id}/staff/accounts", a.requireRole(domain.RoleOrganizer, a.limit(a.staffLimiter, true, a.createStaffAccount)))
	mux.HandleFunc("DELETE /api/organizer/events/{id}/staff/{userId}", a.requireRole(domain.RoleOrganizer, a.removeStaff))
	mux.HandleFunc("GET /api/organizer/events/{id}/checkins", a.requireRole(domain.RoleOrganizer, a.eventCheckIns))
	mux.HandleFunc("GET /api/organizer/orders", a.requireRole(domain.RoleOrganizer, a.organizerOrders))
	mux.HandleFunc("GET /api/organizer/templates", a.requireRole(domain.RoleOrganizer, a.listTemplates))
	mux.HandleFunc("GET /api/organizer/events/{id}/stats", a.requireRole(domain.RoleOrganizer, a.eventStats))
	// FR-16, UC-15: ekspor CSV.
	mux.HandleFunc("GET /api/organizer/events/{id}/export/tickets.csv", a.requireRole(domain.RoleOrganizer, a.exportTickets))
	mux.HandleFunc("GET /api/organizer/events/{id}/export/sales.csv", a.requireRole(domain.RoleOrganizer, a.exportSales))
	mux.HandleFunc("POST /api/organizer/zones/{zoneId}/seats/{seatId}/block", a.requireRole(domain.RoleOrganizer, a.blockSeat))

	// Admin (FR-02)
	mux.HandleFunc("GET /api/admin/organizers", a.requireRole(domain.RoleAdmin, a.adminOrganizers))
	mux.HandleFunc("GET /api/admin/events", a.requireRole(domain.RoleAdmin, a.adminEvents))
	mux.HandleFunc("GET /api/admin/orders", a.requireRole(domain.RoleAdmin, a.adminOrders))
	mux.HandleFunc("POST /api/admin/events/{id}/review", a.requireRole(domain.RoleAdmin, a.reviewEvent))
	mux.HandleFunc("POST /api/admin/organizers/{id}/verify", a.requireRole(domain.RoleAdmin, a.verifyOrganizer))
	mux.HandleFunc("POST /api/admin/orders/{id}/refunded", a.requireRole(domain.RoleAdmin, a.markRefunded))

	mux.HandleFunc("/api/", func(w http.ResponseWriter, r *http.Request) {
		writeErr(w, http.StatusNotFound, "NOT_FOUND", "endpoint tidak ditemukan")
	})
	mux.Handle("/", a.spa())

	return chain(mux, a.requestLog, a.securityHeaders, a.loadSession, a.csrfExceptWebhook)
}

// Webhook tidak memakai cookie, sehingga tidak butuh CSRF; keasliannya dicek dengan signature.
func (a *API) csrfExceptWebhook(next http.Handler) http.Handler {
	protected := a.csrf(next)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/webhooks/payment" {
			next.ServeHTTP(w, r)
			return
		}
		protected.ServeHTTP(w, r)
	})
}

// spa menyajikan build frontend yang di-embed dan mengembalikan index.html untuk rute SPA.
func (a *API) spa() http.Handler {
	files := http.FileServerFS(a.web)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p := strings.TrimPrefix(r.URL.Path, "/")
		if p != "" {
			if f, err := a.web.Open(p); err == nil {
				f.Close()
				if strings.HasPrefix(p, "assets/") {
					w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
				}
				files.ServeHTTP(w, r)
				return
			}
		}
		w.Header().Set("Cache-Control", "no-cache")
		http.ServeFileFS(w, r, a.web, "index.html")
	})
}

// ---------- Helper JSON ----------

const maxBody = 1 << 20 // 1 MB

func decode(w http.ResponseWriter, r *http.Request, dst any) error {
	return decodeLimit(w, r, dst, maxBody)
}

// decodeLimit sama dengan decode tetapi dengan batas body sendiri, dipakai
// endpoint unggah gambar yang lebih besar dari 1 MB.
func decodeLimit(w http.ResponseWriter, r *http.Request, dst any, limit int64) error {
	r.Body = http.MaxBytesReader(w, r.Body, limit)
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		return domain.ErrInvalidInput
	}
	if dec.Decode(&struct{}{}) != io.EOF {
		return domain.ErrInvalidInput
	}
	return nil
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeErr(w http.ResponseWriter, status int, code, msg string) {
	writeJSON(w, status, map[string]any{"error": code, "message": msg})
}

// fail memetakan error domain ke HTTP. Error yang tidak dikenal dicatat di log
// dan ke klien hanya dikirim pesan umum (tidak membocorkan detail internal).
func (a *API) fail(w http.ResponseWriter, r *http.Request, err error) {
	var seatErr *domain.SeatUnavailableError
	switch {
	case errors.As(err, &seatErr):
		writeJSON(w, http.StatusConflict, map[string]any{"error": "SEAT_UNAVAILABLE",
			"message": "sebagian kursi sudah tidak tersedia", "unavailableSeats": seatErr.Seats})
	case errors.Is(err, domain.ErrNotFound):
		writeErr(w, http.StatusNotFound, "NOT_FOUND", "data tidak ditemukan")
	case errors.Is(err, domain.ErrForbidden):
		writeErr(w, http.StatusForbidden, "FORBIDDEN", "akses ditolak")
	case errors.Is(err, domain.ErrQuotaInsufficient):
		writeErr(w, http.StatusConflict, "QUOTA_INSUFFICIENT", err.Error())
	case errors.Is(err, domain.ErrHoldExpired):
		writeErr(w, http.StatusGone, "HOLD_EXPIRED", err.Error())
	case errors.Is(err, domain.ErrInvalidState):
		writeErr(w, http.StatusConflict, "INVALID_STATE", err.Error())
	case errors.Is(err, domain.ErrEventNotOnSale):
		writeErr(w, http.StatusConflict, "NOT_ON_SALE", err.Error())
	case errors.Is(err, domain.ErrLimitExceeded), errors.Is(err, domain.ErrEmptySelection),
		errors.Is(err, domain.ErrSelectionMismatch), errors.Is(err, domain.ErrInvalidInput):
		writeErr(w, http.StatusBadRequest, "INVALID_INPUT", err.Error())
	case errors.Is(err, domain.ErrGatewayUnavailable):
		// Pesan sudah disusun untuk pembeli; detail gateway hanya ada di log.
		writeErr(w, http.StatusBadGateway, "PAYMENT_UNAVAILABLE", "pembayaran belum bisa dibuat, coba lagi atau pilih metode lain")
	case errors.Is(err, domain.ErrInvalidCredentials):
		writeErr(w, http.StatusUnauthorized, "INVALID_CREDENTIALS", err.Error())
	case errors.Is(err, domain.ErrEmailTaken):
		writeErr(w, http.StatusConflict, "EMAIL_TAKEN", err.Error())
	case errors.Is(err, domain.ErrIdempotencyKeyReused):
		writeErr(w, http.StatusUnprocessableEntity, "IDEMPOTENCY_KEY_REUSED", err.Error())
	case errors.Is(err, domain.ErrPaymentInProgress):
		w.Header().Set("Retry-After", "2")
		writeErr(w, http.StatusConflict, "PAYMENT_IN_PROGRESS", err.Error())
	case errors.Is(err, domain.ErrStorageUnavailable):
		// Detail bucket (kode error S3) hanya dicatat di log server.
		id, _ := r.Context().Value(ctxRequestID).(string)
		a.log.Warn("penyimpanan gambar gagal", "request_id", id, "err", err)
		writeErr(w, http.StatusServiceUnavailable, "STORAGE_UNAVAILABLE", "penyimpanan gambar sedang tidak tersedia, coba lagi nanti")
	default:
		id, _ := r.Context().Value(ctxRequestID).(string)
		a.log.Error("internal error", "request_id", id, "err", err)
		writeErr(w, http.StatusInternalServerError, "INTERNAL", "terjadi kesalahan, coba lagi")
	}
}

func timeOrNil(t *time.Time) any {
	if t == nil {
		return nil
	}
	return t
}
