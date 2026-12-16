package httpapi

import (
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"ztix/internal/domain"
	"ztix/internal/monitor"
	"ztix/internal/staff"
)

// ---------- Daftar transaksi (pembeli dan Event Partner) ----------

type orderSummaryDTO struct {
	ID            string             `json:"id"`
	Code          string             `json:"code"`
	Status        domain.OrderStatus `json:"status"`
	EventID       string             `json:"eventId"`
	EventTitle    string             `json:"eventTitle"`
	EventStartAt  time.Time          `json:"eventStartAt"`
	ZoneName      string             `json:"zoneName"`
	ZoneType      domain.ZoneType    `json:"zoneType"`
	Quantity      int                `json:"quantity"`
	SeatLabels    []string           `json:"seatLabels"`
	Subtotal      int64              `json:"subtotal"`
	ServiceFee    int64              `json:"serviceFee"`
	Total         int64              `json:"total"`
	Method        any                `json:"method"` // null bila belum memilih metode bayar
	CreatedAt     time.Time          `json:"createdAt"`
	HoldExpiresAt time.Time          `json:"holdExpiresAt"`
	PaidAt        any                `json:"paidAt"`
	UpdatedAt     time.Time          `json:"updatedAt"`
}

// partnerOrderDTO menambah kontak pembeli. Nomor WhatsApp tidak dikirim.
type partnerOrderDTO struct {
	orderSummaryDTO
	BuyerName  string `json:"buyerName"`
	BuyerEmail string `json:"buyerEmail"`
}

func toOrderSummaryDTO(o monitor.OrderSummary) orderSummaryDTO {
	var method any
	if o.Method != "" {
		method = o.Method
	}
	labels := o.SeatLabels
	if labels == nil {
		labels = []string{}
	}
	return orderSummaryDTO{
		ID: o.ID, Code: o.Code, Status: o.Status, EventID: o.EventID, EventTitle: o.EventTitle,
		EventStartAt: o.EventStartAt, ZoneName: o.ZoneName, ZoneType: o.ZoneType, Quantity: o.Quantity,
		SeatLabels: labels, Subtotal: o.Subtotal, ServiceFee: o.ServiceFee, Total: o.Total, Method: method,
		CreatedAt: o.CreatedAt, HoldExpiresAt: o.HoldExpiresAt, PaidAt: timeOrNil(o.PaidAt), UpdatedAt: o.UpdatedAt,
	}
}

// parsePageRequest membaca ?page=&pageSize=&status=&q=. status boleh berisi
// beberapa nilai, dipisah koma atau diulang (?status=FAILED,CANCELLED).
// Batas nilainya diperiksa di paket monitor.
func parsePageRequest(r *http.Request) (monitor.PageRequest, error) {
	q := r.URL.Query()
	var req monitor.PageRequest
	for name, dst := range map[string]*int{"page": &req.Page, "pageSize": &req.PageSize} {
		if v := q.Get(name); v != "" {
			n, err := strconv.Atoi(v)
			if err != nil || n < 1 {
				return req, fmt.Errorf("%w: %s harus bilangan bulat positif", domain.ErrInvalidInput, name)
			}
			*dst = n
		}
	}
	for _, v := range q["status"] {
		for _, s := range strings.Split(v, ",") {
			if s = strings.TrimSpace(s); s != "" {
				req.Statuses = append(req.Statuses, domain.OrderStatus(s))
			}
		}
	}
	req.Query = q.Get("q")
	return req, nil
}

type pageDTO struct {
	ServerTime time.Time                  `json:"serverTime"`
	Orders     any                        `json:"orders"`
	Page       int                        `json:"page"`
	PageSize   int                        `json:"pageSize"`
	Total      int                        `json:"total"`
	TotalPages int                        `json:"totalPages"`
	Counts     map[domain.OrderStatus]int `json:"counts"`
}

func (a *API) toPageDTO(p monitor.OrderPage, orders any) pageDTO {
	counts := map[domain.OrderStatus]int{}
	for k, v := range p.Counts {
		counts[k] = v
	}
	return pageDTO{ServerTime: a.monitor.Now(), Orders: orders, Page: p.Page, PageSize: p.PageSize,
		Total: p.Total, TotalPages: p.TotalPages, Counts: counts}
}

func (a *API) myOrders(w http.ResponseWriter, r *http.Request) {
	req, err := parsePageRequest(r)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	u, _ := userFrom(r.Context())
	p, err := a.monitor.MyOrders(r.Context(), u.ID, req)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	out := make([]orderSummaryDTO, 0, len(p.Orders))
	for _, o := range p.Orders {
		out = append(out, toOrderSummaryDTO(o))
	}
	writeJSON(w, http.StatusOK, a.toPageDTO(p, out))
}

func (a *API) organizerOrders(w http.ResponseWriter, r *http.Request) {
	eventID := r.URL.Query().Get("eventId")
	if eventID != "" && !isUUID(eventID) {
		a.fail(w, r, domain.ErrNotFound)
		return
	}
	req, err := parsePageRequest(r)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	u, _ := userFrom(r.Context())
	p, summary, err := a.monitor.OrganizerOrders(r.Context(), u.ID, eventID, req)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	out := make([]partnerOrderDTO, 0, len(p.Orders))
	for _, o := range p.Orders {
		out = append(out, partnerOrderDTO{orderSummaryDTO: toOrderSummaryDTO(o), BuyerName: o.BuyerName, BuyerEmail: o.BuyerEmail})
	}
	writeJSON(w, http.StatusOK, struct {
		pageDTO
		Summary map[string]any `json:"summary"`
	}{a.toPageDTO(p, out), map[string]any{"revenue": summary.Revenue, "ticketsSold": summary.TicketsSold}})
}

// ---------- Monitoring check-in ----------

func (a *API) eventCheckIns(w http.ResponseWriter, r *http.Request) {
	eventID := r.PathValue("id")
	if !isUUID(eventID) {
		a.fail(w, r, domain.ErrNotFound)
		return
	}
	u, _ := userFrom(r.Context())
	m, err := a.monitor.CheckIns(r.Context(), u.ID, eventID)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, m)
}

// ---------- Petugas check-in ----------

func (a *API) listStaff(w http.ResponseWriter, r *http.Request) {
	eventID := r.PathValue("id")
	if !isUUID(eventID) {
		a.fail(w, r, domain.ErrNotFound)
		return
	}
	u, _ := userFrom(r.Context())
	out, err := a.staff.List(r.Context(), u.ID, eventID)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

func (a *API) createStaffAccount(w http.ResponseWriter, r *http.Request) {
	// staff.AccountInput tidak punya field role, sehingga body yang mencoba
	// mengirim role ditolak 400 oleh decode (field tidak dikenal).
	var in staff.AccountInput
	if err := decode(w, r, &in); err != nil {
		a.fail(w, r, err)
		return
	}
	eventID := r.PathValue("id")
	if !isUUID(eventID) {
		a.fail(w, r, domain.ErrNotFound)
		return
	}
	u, _ := userFrom(r.Context())
	m, err := a.staff.CreateAccount(r.Context(), u.ID, eventID, in)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, m)
}

func (a *API) removeStaff(w http.ResponseWriter, r *http.Request) {
	eventID, userID := r.PathValue("id"), r.PathValue("userId")
	if !isUUID(eventID) || !isUUID(userID) {
		a.fail(w, r, domain.ErrNotFound)
		return
	}
	u, _ := userFrom(r.Context())
	if err := a.staff.Remove(r.Context(), u.ID, eventID, userID); err != nil {
		a.fail(w, r, err)
		return
	}
	// Session petugas yang dicabut di database juga dihapus dari cache, agar
	// perangkat di pintu masuk langsung keluar di semua instance.
	a.auth.ForgetUser(r.Context(), userID)
	w.WriteHeader(http.StatusNoContent)
}

func (a *API) staffEvents(w http.ResponseWriter, r *http.Request) {
	u, _ := userFrom(r.Context())
	out, err := a.staff.AssignedEvents(r.Context(), u.ID)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

// isUUID memeriksa bentuk UUID (8-4-4-4-12 heksadesimal) sebelum ID dikirim ke
// database, sehingga ID yang rusak dijawab 404 dan bukan error server.
func isUUID(s string) bool {
	if len(s) != 36 {
		return false
	}
	for i, c := range s {
		switch i {
		case 8, 13, 18, 23:
			if c != '-' {
				return false
			}
		default:
			if !(c >= '0' && c <= '9' || c >= 'a' && c <= 'f' || c >= 'A' && c <= 'F') {
				return false
			}
		}
	}
	return true
}
