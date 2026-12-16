package httpapi

import (
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"ztix/internal/auth"
	"ztix/internal/domain"
	"ztix/internal/event"
	"ztix/internal/order"
)

// ---------- Auth ----------

func (a *API) register(w http.ResponseWriter, r *http.Request) {
	var in auth.RegisterInput
	if err := decode(w, r, &in); err != nil {
		a.fail(w, r, err)
		return
	}
	u, err := a.auth.Register(r.Context(), in)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"id": u.ID, "role": u.Role})
}

func (a *API) login(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Email    string `json:"email"`
		Password string `json:"password"`
	}
	if err := decode(w, r, &in); err != nil {
		a.fail(w, r, err)
		return
	}
	s, err := a.auth.Login(r.Context(), in.Email, in.Password)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	a.setSessionCookie(w, s)
	writeJSON(w, http.StatusOK, sessionBody(s.User, s.CSRF))
}

func (a *API) setSessionCookie(w http.ResponseWriter, s auth.Session) {
	http.SetCookie(w, &http.Cookie{
		Name: a.cookieName(), Value: s.Token, Path: "/", Expires: s.ExpiresAt,
		HttpOnly: true, Secure: a.cfg.CookieSecure, SameSite: http.SameSiteLaxMode,
	})
}

func sessionBody(u domain.User, csrf string) map[string]any {
	return map[string]any{
		"user":      map[string]any{"id": u.ID, "name": u.Name, "email": u.Email, "role": u.Role, "verified": u.Verified},
		"csrfToken": csrf,
	}
}

func (a *API) session(w http.ResponseWriter, r *http.Request) {
	u, _ := userFrom(r.Context())
	csrf, _ := r.Context().Value(ctxCSRF).(string)
	writeJSON(w, http.StatusOK, sessionBody(u, csrf))
}

func (a *API) logout(w http.ResponseWriter, r *http.Request) {
	if c, err := r.Cookie(a.cookieName()); err == nil {
		_ = a.auth.Logout(r.Context(), c.Value)
	}
	http.SetCookie(w, &http.Cookie{Name: a.cookieName(), Value: "", Path: "/", MaxAge: -1,
		HttpOnly: true, Secure: a.cfg.CookieSecure, SameSite: http.SameSiteLaxMode})
	w.WriteHeader(http.StatusNoContent)
}

// ---------- Katalog ----------

type eventDTO struct {
	ID        string `json:"id"`
	Title     string `json:"title"`
	VenueName string `json:"venueName"`
	// VenueMapURL menunjuk ke GET /api/events/{id}/venue-map, kosong bila belum ada denah.
	VenueMapURL        string    `json:"venueMapUrl,omitempty"`
	StartAt            time.Time `json:"startAt"`
	SalesStart         time.Time `json:"salesStart"`
	SalesEnd           time.Time `json:"salesEnd"`
	MaxTicketsPerOrder int       `json:"maxTicketsPerOrder"`
	HoldMinutes        int       `json:"holdMinutes"`
	// ImageURL menunjuk ke GET /api/events/{id}/banner, kosong bila belum ada banner.
	ImageURL string `json:"imageUrl,omitempty"`
	// MinPrice adalah harga tiket termurah tanpa biaya layanan, null bila belum ada zona.
	MinPrice *int64 `json:"minPrice"`
}

func toEventDTO(e domain.Event) eventDTO {
	return eventDTO{
		ID: e.ID, Title: e.Title, VenueName: e.VenueName, VenueMapURL: event.MediaURL(e, event.MediaVenueMap),
		StartAt: e.StartAt, SalesStart: e.SalesStart, SalesEnd: e.SalesEnd,
		MaxTicketsPerOrder: e.MaxTicketsPerOrder, HoldMinutes: e.HoldMinutes,
		ImageURL: event.MediaURL(e, event.MediaBanner), MinPrice: e.MinPrice,
	}
}

// ---------- Gambar event: banner dan denah ----------

// eventMedia menyajikan gambar dari bucket privat lewat origin ZTix sendiri.
func (a *API) eventMedia(kind event.MediaKind) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id := r.PathValue("id")
		if !isUUID(id) {
			a.fail(w, r, domain.ErrNotFound)
			return
		}
		viewer := ""
		if u, ok := userFrom(r.Context()); ok {
			viewer = u.ID
		}
		img, public, err := a.events.Media(r.Context(), viewer, id, kind)
		if err != nil {
			a.fail(w, r, err)
			return
		}
		h := w.Header()
		h.Set("Content-Type", img.ContentType)
		h.Set("Content-Length", strconv.Itoa(len(img.Data)))
		// Alamat gambar membawa ?v=<waktu ubah>, jadi aman di-cache lama. Gambar
		// event yang belum tayang hanya untuk pemiliknya dan tidak boleh di-cache bersama.
		if public {
			h.Set("Cache-Control", "public, max-age=31536000, immutable")
		} else {
			h.Set("Cache-Control", "private, no-store")
		}
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(img.Data)
	}
}

func (a *API) setEventMedia(kind event.MediaKind) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			// Data adalah isi berkas JPEG atau PNG dalam base64 standar, tanpa awalan data:.
			Data string `json:"data"`
		}
		// Base64 memperbesar data sekitar 4/3, ditambah sedikit ruang untuk JSON.
		if err := decodeLimit(w, r, &in, event.MaxMediaBytes*4/3+4<<10); err != nil {
			a.fail(w, r, err)
			return
		}
		id := r.PathValue("id")
		if !isUUID(id) {
			a.fail(w, r, domain.ErrNotFound)
			return
		}
		u, _ := userFrom(r.Context())
		if err := a.events.SetMedia(r.Context(), u.ID, id, kind, in.Data); err != nil {
			a.fail(w, r, err)
			return
		}
		e, _, err := a.events.GetOwned(r.Context(), u.ID, id)
		if err != nil {
			a.fail(w, r, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]string{"imageUrl": event.MediaURL(e, kind)})
	}
}

func (a *API) deleteEventMedia(kind event.MediaKind) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id := r.PathValue("id")
		if !isUUID(id) {
			a.fail(w, r, domain.ErrNotFound)
			return
		}
		u, _ := userFrom(r.Context())
		if err := a.events.DeleteMedia(r.Context(), u.ID, id, kind); err != nil {
			a.fail(w, r, err)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	}
}

type zoneDTO struct {
	ID            string               `json:"id"`
	Name          string               `json:"name"`
	Type          domain.ZoneType      `json:"type"`
	Rows          int                  `json:"rows,omitempty"`
	Columns       int                  `json:"columns,omitempty"`
	PriceRegular  int64                `json:"priceRegular,omitempty"`
	PriceVIP      int64                `json:"priceVip,omitempty"`
	StagePosition domain.StagePosition `json:"stagePosition,omitempty"`
	// StageAreas: panggung di dalam grid (sel S), hanya untuk zona kursi.
	StageAreas     []domain.StageArea `json:"stageAreas,omitempty"`
	Price          int64              `json:"price,omitempty"`
	RemainingQuota int                `json:"remainingQuota,omitempty"`
}

func (a *API) listEvents(w http.ResponseWriter, r *http.Request) {
	evs, err := a.events.ListPublished(r.Context())
	if err != nil {
		a.fail(w, r, err)
		return
	}
	out := make([]eventDTO, 0, len(evs))
	for _, e := range evs {
		out = append(out, toEventDTO(e))
	}
	writeJSON(w, http.StatusOK, out)
}

func (a *API) getEvent(w http.ResponseWriter, r *http.Request) {
	e, zones, err := a.events.GetPublic(r.Context(), r.PathValue("id"))
	if err != nil {
		a.fail(w, r, err)
		return
	}
	zs := make([]zoneDTO, 0, len(zones))
	for _, z := range zones {
		d := zoneDTO{ID: z.ID, Name: z.Name, Type: z.Type}
		if z.Type == domain.ZoneSeated {
			d.Rows, d.Columns, d.PriceRegular, d.PriceVIP = z.Rows, z.Columns, z.PriceRegular, z.PriceVIP
			d.StagePosition, d.StageAreas = z.StagePosition, z.StageAreas
		} else {
			d.Price, d.RemainingQuota = z.Price, z.RemainingQuota()
		}
		zs = append(zs, d)
	}
	writeJSON(w, http.StatusOK, map[string]any{"event": toEventDTO(e), "zones": zs})
}

func (a *API) seatMap(w http.ResponseWriter, r *http.Request) {
	seats, err := a.events.SeatMap(r.Context(), r.PathValue("id"))
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, seats)
}

// ---------- Order (UC-07) ----------

type orderDTO struct {
	ID            string             `json:"id"`
	Code          string             `json:"code"`
	Status        domain.OrderStatus `json:"status"`
	ZoneID        string             `json:"zoneId"`
	ZoneType      domain.ZoneType    `json:"zoneType"`
	Quantity      int                `json:"quantity"`
	Subtotal      int64              `json:"subtotal"`
	ServiceFee    int64              `json:"serviceFee"`
	Total         int64              `json:"total"`
	HoldExpiresAt time.Time          `json:"holdExpiresAt"`
	ServerTime    time.Time          `json:"serverTime"` // agar hitung mundur di browser tidak bergantung jam perangkat
}

func toOrderDTO(o domain.Order) orderDTO {
	return orderDTO{o.ID, o.Code, o.Status, o.ZoneID, o.ZoneType, len(o.Items), o.Subtotal, o.ServiceFee, o.Total, o.HoldExpiresAt, time.Now()}
}

func (a *API) createOrder(w http.ResponseWriter, r *http.Request) {
	var in struct {
		ZoneID    string           `json:"zoneId"`
		Selection domain.Selection `json:"selection"`
	}
	if err := decode(w, r, &in); err != nil {
		a.fail(w, r, err)
		return
	}
	u, _ := userFrom(r.Context())
	// Idempotency-Key membuat klik ganda, retry jaringan, dan refresh tidak
	// membuat order kedua (dan tidak menahan kuota dua kali).
	key := strings.TrimSpace(r.Header.Get("Idempotency-Key"))
	o, replayed, err := a.orders.CreateOrderIdempotent(r.Context(), u.ID, key, in.ZoneID, in.Selection)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	if replayed {
		w.Header().Set("Idempotent-Replayed", "true")
		writeJSON(w, http.StatusOK, toOrderDTO(o))
		return
	}
	writeJSON(w, http.StatusCreated, toOrderDTO(o))
}

func (a *API) getOrder(w http.ResponseWriter, r *http.Request) {
	u, _ := userFrom(r.Context())
	o, err := a.orders.Get(r.Context(), u.ID, r.PathValue("id"))
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, toOrderDTO(o))
}

func (a *API) checkout(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Contact order.Contact        `json:"contact"`
		Method  domain.PaymentMethod `json:"method"`
	}
	if err := decode(w, r, &in); err != nil {
		a.fail(w, r, err)
		return
	}
	u, _ := userFrom(r.Context())
	ins, err := a.orders.Checkout(r.Context(), u.ID, r.PathValue("id"), in.Contact, in.Method)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, ins)
}

func (a *API) paymentInstruction(w http.ResponseWriter, r *http.Request) {
	u, _ := userFrom(r.Context())
	o, err := a.orders.Get(r.Context(), u.ID, r.PathValue("id"))
	if err != nil {
		a.fail(w, r, err)
		return
	}
	ins, err := a.payRepo.LatestInstruction(r.Context(), o.ID)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, ins)
}

func (a *API) cancelOrder(w http.ResponseWriter, r *http.Request) {
	u, _ := userFrom(r.Context())
	if err := a.orders.Cancel(r.Context(), u.ID, r.PathValue("id")); err != nil {
		a.fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (a *API) myTickets(w http.ResponseWriter, r *http.Request) {
	u, _ := userFrom(r.Context())
	ts, err := a.tickets.ListByBuyer(r.Context(), u.ID)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	out := make([]map[string]any, 0, len(ts))
	for _, t := range ts {
		out = append(out, map[string]any{
			"id": t.ID, "eventId": t.EventID, "zoneName": t.ZoneName, "seatLabel": t.SeatLabel,
			"qrToken": t.QRToken, "status": t.Status, "issuedAt": t.IssuedAt, "checkedInAt": timeOrNil(t.CheckedInAt),
		})
	}
	writeJSON(w, http.StatusOK, out)
}

// ---------- Webhook payment gateway (SEQ-22, SEQ-35) ----------

func (a *API) paymentWebhook(w http.ResponseWriter, r *http.Request) {
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 64<<10))
	if err != nil {
		writeErr(w, http.StatusBadRequest, "INVALID_INPUT", "payload terlalu besar")
		return
	}
	callbackToken := r.Header.Get("x-callback-token")
	err = a.payments.HandleNotification(r.Context(), callbackToken, body)
	switch {
	case err == nil:
		writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
	case isErr(err, domain.ErrInvalidSignature):
		writeErr(w, http.StatusForbidden, "INVALID_SIGNATURE", "signature tidak valid")
	case isErr(err, domain.ErrAmountMismatch), isErr(err, domain.ErrInvalidInput), isErr(err, domain.ErrNotFound):
		writeErr(w, http.StatusBadRequest, "REJECTED", "notifikasi ditolak")
	default:
		a.fail(w, r, err)
	}
}

// ---------- Check-in ----------

func (a *API) checkIn(w http.ResponseWriter, r *http.Request) {
	var in struct {
		EventID string `json:"eventId"`
		Token   string `json:"token"`
	}
	if err := decode(w, r, &in); err != nil {
		a.fail(w, r, err)
		return
	}
	if !isUUID(in.EventID) {
		// ID event yang rusak diperlakukan sama dengan event yang tidak ditugaskan.
		a.fail(w, r, domain.ErrForbidden)
		return
	}
	u, _ := userFrom(r.Context())
	res, err := a.checkins.CheckIn(r.Context(), u.ID, in.EventID, in.Token)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

// ---------- Penyelenggara ----------

type organizerEventDTO struct {
	eventDTO
	Status       domain.EventStatus `json:"status"`
	LayoutLocked bool               `json:"layoutLocked"`
	// VenueCapacity: kapasitas izin venue, null untuk event lama yang belum mengisinya.
	VenueCapacity *int `json:"venueCapacity"`
	// CapacityUsed: kursi ditambah kuota berdiri semua zona. Hanya di detail event.
	CapacityUsed *int `json:"capacityUsed,omitempty"`
}

func toOrganizerEventDTO(e domain.Event) organizerEventDTO {
	return organizerEventDTO{eventDTO: toEventDTO(e), Status: e.Status, LayoutLocked: e.LayoutLocked,
		VenueCapacity: e.VenueCapacity}
}

type organizerZoneDTO struct {
	ID           string          `json:"id"`
	Name         string          `json:"name"`
	Type         domain.ZoneType `json:"type"`
	Rows         int             `json:"rows"`
	Columns      int             `json:"columns"`
	PriceRegular int64           `json:"priceRegular"`
	PriceVIP     int64           `json:"priceVip"`
	Price        int64           `json:"price"`
	Capacity     int             `json:"capacity"`
	HeldCount    int             `json:"heldCount"`
	SoldCount    int             `json:"soldCount"`
	// StagePosition hanya berarti untuk zona kursi; zona berdiri selalu TOP.
	StagePosition domain.StagePosition `json:"stagePosition"`
	// StageAreas: panggung di dalam grid (sel S); selalu array, kosong untuk zona berdiri.
	StageAreas []domain.StageArea `json:"stageAreas"`
}

func (a *API) listMyEvents(w http.ResponseWriter, r *http.Request) {
	u, _ := userFrom(r.Context())
	evs, err := a.events.ListOwned(r.Context(), u.ID)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	out := make([]organizerEventDTO, 0, len(evs))
	for _, e := range evs {
		out = append(out, toOrganizerEventDTO(e))
	}
	writeJSON(w, http.StatusOK, out)
}

func (a *API) getMyEvent(w http.ResponseWriter, r *http.Request) {
	u, _ := userFrom(r.Context())
	e, zones, err := a.events.GetOwned(r.Context(), u.ID, r.PathValue("id"))
	if err != nil {
		a.fail(w, r, err)
		return
	}
	zs := make([]organizerZoneDTO, 0, len(zones))
	for _, z := range zones {
		areas := z.StageAreas
		if areas == nil {
			areas = []domain.StageArea{}
		}
		zs = append(zs, organizerZoneDTO{z.ID, z.Name, z.Type, z.Rows, z.Columns, z.PriceRegular, z.PriceVIP,
			z.Price, z.Capacity, z.HeldCount, z.SoldCount, z.StagePosition, areas})
	}
	used, err := a.events.CapacityUsed(r.Context(), u.ID, e.ID)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	dto := toOrganizerEventDTO(e)
	dto.CapacityUsed = &used
	writeJSON(w, http.StatusOK, map[string]any{"event": dto, "zones": zs})
}

func (a *API) mySeatMap(w http.ResponseWriter, r *http.Request) {
	u, _ := userFrom(r.Context())
	seats, err := a.events.OwnedSeatMap(r.Context(), u.ID, r.PathValue("zoneId"))
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, seats)
}

func (a *API) createEvent(w http.ResponseWriter, r *http.Request) {
	var in event.EventInput
	if err := decode(w, r, &in); err != nil {
		a.fail(w, r, err)
		return
	}
	u, _ := userFrom(r.Context())
	e, err := a.events.CreateEvent(r.Context(), u.ID, in)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, toOrganizerEventDTO(e))
}

func (a *API) addSeatedZone(w http.ResponseWriter, r *http.Request) {
	var in event.SeatedZoneInput
	if err := decode(w, r, &in); err != nil {
		a.fail(w, r, err)
		return
	}
	u, _ := userFrom(r.Context())
	z, err := a.events.AddSeatedZone(r.Context(), u.ID, r.PathValue("id"), in)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"id": z.ID, "rows": z.Rows, "columns": z.Columns})
}

func (a *API) addStandingZone(w http.ResponseWriter, r *http.Request) {
	var in event.StandingZoneInput
	if err := decode(w, r, &in); err != nil {
		a.fail(w, r, err)
		return
	}
	u, _ := userFrom(r.Context())
	z, err := a.events.AddStandingZone(r.Context(), u.ID, r.PathValue("id"), in)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"id": z.ID})
}

func (a *API) submitEvent(w http.ResponseWriter, r *http.Request) {
	u, _ := userFrom(r.Context())
	if err := a.events.SubmitForReview(r.Context(), u.ID, r.PathValue("id")); err != nil {
		a.fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (a *API) addStaff(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Email string `json:"email"`
	}
	if err := decode(w, r, &in); err != nil {
		a.fail(w, r, err)
		return
	}
	u, _ := userFrom(r.Context())
	if err := a.events.AddStaff(r.Context(), u.ID, r.PathValue("id"), in.Email); err != nil {
		a.fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (a *API) listTemplates(w http.ResponseWriter, r *http.Request) {
	u, _ := userFrom(r.Context())
	ts, err := a.events.ListTemplates(r.Context(), u.ID)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, ts)
}

func (a *API) eventStats(w http.ResponseWriter, r *http.Request) {
	u, _ := userFrom(r.Context())
	st, err := a.events.Stats(r.Context(), u.ID, r.PathValue("id"))
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, st)
}

func (a *API) blockSeat(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Blocked bool `json:"blocked"`
	}
	if err := decode(w, r, &in); err != nil {
		a.fail(w, r, err)
		return
	}
	u, _ := userFrom(r.Context())
	if err := a.events.SetSeatBlocked(r.Context(), u.ID, r.PathValue("zoneId"), r.PathValue("seatId"), in.Blocked); err != nil {
		a.fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// ---------- Admin ----------

func (a *API) reviewEvent(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Approve bool `json:"approve"`
	}
	if err := decode(w, r, &in); err != nil {
		a.fail(w, r, err)
		return
	}
	u, _ := userFrom(r.Context())
	if err := a.events.Review(r.Context(), u.ID, r.PathValue("id"), in.Approve); err != nil {
		a.fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (a *API) verifyOrganizer(w http.ResponseWriter, r *http.Request) {
	u, _ := userFrom(r.Context())
	if err := a.verifier.VerifyOrganizer(r.Context(), u.ID, r.PathValue("id")); err != nil {
		a.fail(w, r, err)
		return
	}
	// Session penyelenggara di cache masih membawa status belum terverifikasi.
	a.auth.ForgetUser(r.Context(), r.PathValue("id"))
	w.WriteHeader(http.StatusNoContent)
}

func (a *API) adminOrganizers(w http.ResponseWriter, r *http.Request) {
	verified := false
	if v := r.URL.Query().Get("verified"); v != "" {
		b, err := strconv.ParseBool(v)
		if err != nil {
			writeErr(w, http.StatusBadRequest, "INVALID_INPUT", "parameter verified harus true atau false")
			return
		}
		verified = b
	}
	out, err := a.admin.Organizers(r.Context(), verified)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

func (a *API) adminEvents(w http.ResponseWriter, r *http.Request) {
	status := domain.EventStatus(r.URL.Query().Get("status"))
	if status == "" {
		status = domain.EventPendingReview
	}
	out, err := a.admin.Events(r.Context(), status)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

func (a *API) adminOrders(w http.ResponseWriter, r *http.Request) {
	status := domain.OrderStatus(r.URL.Query().Get("status"))
	if status == "" {
		status = domain.OrderNeedsRefund
	}
	out, err := a.admin.Orders(r.Context(), status)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

// markRefunded = UC-16 langkah 4. Hanya mencatat bahwa dana sudah dikembalikan
// lewat dashboard Xendit; endpoint ini tidak memindahkan uang.
func (a *API) markRefunded(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if !isUUID(id) {
		a.fail(w, r, domain.ErrNotFound)
		return
	}
	var in struct {
		Reference string `json:"reference"`
	}
	if err := decode(w, r, &in); err != nil {
		a.fail(w, r, err)
		return
	}
	u, _ := userFrom(r.Context())
	if err := a.admin.MarkRefunded(r.Context(), u.ID, id, in.Reference); err != nil {
		a.fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func isErr(err, target error) bool { return err != nil && errors.Is(err, target) }
