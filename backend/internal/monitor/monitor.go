// Package monitor berisi tampilan baca-saja untuk daftar transaksi pembeli dan
// Event Partner, serta monitoring check-in per event (FR-14, FR-15, US-08).
// Paket ini tidak mengubah data; perubahan status order tetap di paket order.
package monitor

import (
	"context"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"ztix/internal/domain"
)

const (
	DefaultPageSize = 20
	MaxPageSize     = 100
	// MaxPage mencegah OFFSET yang sangat besar. Dengan 100 baris per halaman,
	// batas ini setara satu juta order, jauh di atas kebutuhan satu akun.
	MaxPage         = 10_000
	MaxQueryLength  = 100
	CheckInLogLimit = 200
)

// OrderSummary adalah satu baris daftar transaksi. Bentuk JSON-nya disusun di
// paket httpapi, karena pembeli dan Event Partner menerima field yang berbeda.
type OrderSummary struct {
	ID            string
	Code          string
	Status        domain.OrderStatus
	EventID       string
	EventTitle    string
	EventStartAt  time.Time
	ZoneName      string
	ZoneType      domain.ZoneType
	Quantity      int
	SeatLabels    []string
	Subtotal      int64
	ServiceFee    int64
	Total         int64
	Method        domain.PaymentMethod // kosong bila pembeli belum memilih metode bayar
	CreatedAt     time.Time
	HoldExpiresAt time.Time
	PaidAt        *time.Time
	UpdatedAt     time.Time
	// Nama dan email kontak pembeli, hanya dikirim ke Event Partner. Nomor
	// WhatsApp sengaja tidak diambil.
	BuyerName  string
	BuyerEmail string
}

// OrderScope menentukan order mana yang boleh dibaca. Tepat satu dari BuyerID
// atau OrganizerID wajib diisi, sehingga query selalu dibatasi ke data milik
// pengguna yang login.
type OrderScope struct {
	BuyerID     string
	OrganizerID string
	EventID     string
	// Query mencari kode order, nama, atau email pembeli. Hanya untuk Event Partner.
	Query string
}

// OrderFilter = scope + saringan status + halaman.
type OrderFilter struct {
	OrderScope
	Statuses []domain.OrderStatus // kosong berarti semua status
	Offset   int
	Limit    int
}

// PageRequest adalah parameter halaman dari klien, belum divalidasi.
type PageRequest struct {
	Page     int
	PageSize int
	Statuses []domain.OrderStatus
	Query    string
}

// OrderPage adalah satu halaman daftar transaksi.
type OrderPage struct {
	Orders     []OrderSummary
	Page       int
	PageSize   int
	Total      int // jumlah order yang cocok dengan saringan status
	TotalPages int
	// Counts adalah jumlah order per status di scope yang sama, tanpa saringan
	// status, untuk angka di chip filter.
	Counts map[domain.OrderStatus]int
}

// PartnerSummary dihitung dari semua order lunas di scope (pemilik dan event),
// tanpa saringan status atau kata pencarian.
type PartnerSummary struct {
	Revenue     int64 // jumlah subtotal order PAID, tanpa biaya layanan
	TicketsSold int
}

type CheckInOutcome string

const (
	OutcomeValid       CheckInOutcome = "VALID"
	OutcomeAlreadyUsed CheckInOutcome = "ALREADY_USED"
	OutcomeWrongEvent  CheckInOutcome = "WRONG_EVENT"
	OutcomeNotFound    CheckInOutcome = "NOT_FOUND"
)

// CheckInLog adalah satu pindaian. Token QR tidak pernah ikut.
type CheckInLog struct {
	ID        string         `json:"id"`
	At        time.Time      `json:"at"`
	Outcome   CheckInOutcome `json:"outcome"`
	StaffName string         `json:"staffName"`
	ZoneName  string         `json:"zoneName,omitempty"`
	SeatLabel string         `json:"seatLabel,omitempty"`
	OrderCode string         `json:"orderCode,omitempty"`
}

type CheckInMonitor struct {
	ServerTime   time.Time    `json:"serverTime"`
	TotalTickets int          `json:"totalTickets"`
	CheckedIn    int          `json:"checkedIn"`
	Logs         []CheckInLog `json:"logs"`
}

// TicketExportRow adalah satu tiket terbit untuk ekspor data pembeli (FR-16).
// Nomor WhatsApp pembeli sengaja tidak ikut, sama dengan daftar transaksi.
type TicketExportRow struct {
	OrderCode   string
	BuyerName   string
	BuyerEmail  string
	ZoneName    string
	SeatLabel   string           // kosong untuk zona berdiri
	SeatClass   domain.SeatClass // kosong untuk zona berdiri
	Price       int64            // harga tiket tanpa biaya layanan
	Status      string           // ACTIVE atau USED
	PaidAt      *time.Time
	CheckedInAt *time.Time
}

// MaxExportRows membatasi satu file ekspor. Kapasitas venue maksimal satu juta,
// tetapi satu file CSV sebesar itu tidak berguna di spreadsheet.
const MaxExportRows = 200_000

type Repository interface {
	// EachTicket memanggil fn untuk setiap tiket ACTIVE atau USED milik event,
	// diurutkan per kode order lalu posisi kursi, paling banyak limit baris.
	EachTicket(ctx context.Context, eventID string, limit int, fn func(TicketExportRow) error) error
	// EventOrganizer mengembalikan ID penyelenggara pemilik event, atau ErrNotFound.
	EventOrganizer(ctx context.Context, eventID string) (string, error)
	// ListOrders: order menunggu pembayaran dulu, lalu yang terbaru.
	ListOrders(ctx context.Context, f OrderFilter) ([]OrderSummary, error)
	CountByStatus(ctx context.Context, s OrderScope) (map[domain.OrderStatus]int, error)
	PaidSummary(ctx context.Context, s OrderScope) (PartnerSummary, error)
	// TicketCounts: total = tiket ACTIVE + USED, used = tiket USED.
	TicketCounts(ctx context.Context, eventID string) (total, used int, err error)
	ListCheckInLogs(ctx context.Context, eventID string, limit int) ([]CheckInLog, error)
	Audit(ctx context.Context, actorID, action, target string, detail map[string]any) error
}

type Service struct {
	repo Repository
	now  func() time.Time
}

func NewService(r Repository) *Service { return &Service{repo: r, now: time.Now} }

// Now dipakai handler untuk serverTime agar hitung mundur di browser tidak
// bergantung jam perangkat (FR-08).
func (s *Service) Now() time.Time { return s.now() }

// MyOrders: order milik pembeli, termasuk yang belum dibayar, kedaluwarsa,
// gagal, dan dibatalkan. Kata pencarian diabaikan untuk pembeli.
func (s *Service) MyOrders(ctx context.Context, buyerID string, req PageRequest) (OrderPage, error) {
	if buyerID == "" {
		return OrderPage{}, domain.ErrForbidden
	}
	req.Query = ""
	return s.page(ctx, OrderScope{BuyerID: buyerID}, req)
}

// OrganizerOrders: order untuk event milik penyelenggara. eventID milik
// penyelenggara lain dijawab ErrNotFound agar keberadaan ID tidak bocor.
func (s *Service) OrganizerOrders(ctx context.Context, organizerID, eventID string, req PageRequest) (OrderPage, PartnerSummary, error) {
	if organizerID == "" {
		return OrderPage{}, PartnerSummary{}, domain.ErrForbidden
	}
	if eventID != "" {
		if err := s.owned(ctx, organizerID, eventID); err != nil {
			return OrderPage{}, PartnerSummary{}, err
		}
	}
	scope := OrderScope{OrganizerID: organizerID, EventID: eventID}
	summary, err := s.repo.PaidSummary(ctx, scope)
	if err != nil {
		return OrderPage{}, PartnerSummary{}, err
	}
	p, err := s.page(ctx, scope, req)
	return p, summary, err
}

func (s *Service) page(ctx context.Context, scope OrderScope, req PageRequest) (OrderPage, error) {
	if err := normalize(&req); err != nil {
		return OrderPage{}, err
	}
	scope.Query = req.Query
	counts, err := s.repo.CountByStatus(ctx, scope)
	if err != nil {
		return OrderPage{}, err
	}
	total := 0
	if len(req.Statuses) == 0 {
		for _, n := range counts {
			total += n
		}
	} else {
		for _, st := range req.Statuses {
			total += counts[st]
		}
	}
	out := OrderPage{Page: req.Page, PageSize: req.PageSize, Total: total, Counts: counts,
		TotalPages: (total + req.PageSize - 1) / req.PageSize, Orders: []OrderSummary{}}
	offset := (req.Page - 1) * req.PageSize
	if offset >= total {
		// Halaman di luar jangkauan, misalnya setelah order berpindah status.
		// Dijawab kosong beserta totalPages agar frontend bisa pindah halaman.
		return out, nil
	}
	orders, err := s.repo.ListOrders(ctx, OrderFilter{OrderScope: scope, Statuses: req.Statuses, Offset: offset, Limit: req.PageSize})
	if err != nil {
		return OrderPage{}, err
	}
	if orders != nil {
		out.Orders = orders
	}
	return out, nil
}

// normalize mengisi nilai bawaan dan menolak parameter di luar batas.
func normalize(r *PageRequest) error {
	if r.Page == 0 {
		r.Page = 1
	}
	if r.PageSize == 0 {
		r.PageSize = DefaultPageSize
	}
	if r.Page < 1 || r.Page > MaxPage {
		return fmt.Errorf("%w: halaman 1 sampai %d", domain.ErrInvalidInput, MaxPage)
	}
	if r.PageSize < 1 || r.PageSize > MaxPageSize {
		return fmt.Errorf("%w: jumlah per halaman 1 sampai %d", domain.ErrInvalidInput, MaxPageSize)
	}
	seen := map[domain.OrderStatus]bool{}
	statuses := r.Statuses[:0:0]
	for _, st := range r.Statuses {
		if !validOrderStatus(st) {
			return fmt.Errorf("%w: status order", domain.ErrInvalidInput)
		}
		if !seen[st] {
			seen[st] = true
			statuses = append(statuses, st)
		}
	}
	r.Statuses = statuses
	r.Query = strings.TrimSpace(r.Query)
	if utf8.RuneCountInString(r.Query) > MaxQueryLength {
		return fmt.Errorf("%w: kata pencarian maksimal %d karakter", domain.ErrInvalidInput, MaxQueryLength)
	}
	return nil
}

// CheckIns: progres check-in dan pindaian terbaru untuk satu event (US-08).
func (s *Service) CheckIns(ctx context.Context, organizerID, eventID string) (CheckInMonitor, error) {
	if err := s.owned(ctx, organizerID, eventID); err != nil {
		return CheckInMonitor{}, err
	}
	total, used, err := s.repo.TicketCounts(ctx, eventID)
	if err != nil {
		return CheckInMonitor{}, err
	}
	logs, err := s.repo.ListCheckInLogs(ctx, eventID, CheckInLogLimit)
	if err != nil {
		return CheckInMonitor{}, err
	}
	if logs == nil {
		logs = []CheckInLog{}
	}
	return CheckInMonitor{ServerTime: s.now(), TotalTickets: total, CheckedIn: used, Logs: logs}, nil
}

// ExportTickets mengalirkan data pembeli per tiket untuk event milik
// penyelenggara (FR-16, UC-15). Event milik orang lain dijawab ErrNotFound
// sebelum satu baris pun dibaca.
func (s *Service) ExportTickets(ctx context.Context, organizerID, eventID string, fn func(TicketExportRow) error) error {
	if organizerID == "" {
		return domain.ErrForbidden
	}
	if err := s.owned(ctx, organizerID, eventID); err != nil {
		return err
	}
	return s.repo.EachTicket(ctx, eventID, MaxExportRows, fn)
}

// Jenis ekspor yang dicatat di audit log.
const (
	ExportKindTickets = "tickets"
	ExportKindSales   = "sales"
)

// BeginExport memeriksa kepemilikan event lalu mencatat ekspor ke audit log
// (05-standar-keamanan). Handler memanggilnya sebelum menulis header file
// unduhan, sehingga event milik orang lain tetap dijawab 404 biasa. Bila audit
// gagal dicatat, ekspor ditolak agar tidak ada unduhan data pembeli yang
// tidak tercatat.
func (s *Service) BeginExport(ctx context.Context, organizerID, eventID, kind string) error {
	if organizerID == "" {
		return domain.ErrForbidden
	}
	if kind != ExportKindTickets && kind != ExportKindSales {
		return domain.ErrInvalidInput
	}
	if err := s.owned(ctx, organizerID, eventID); err != nil {
		return err
	}
	return s.repo.Audit(ctx, organizerID, "export."+kind, eventID, nil)
}

func (s *Service) owned(ctx context.Context, organizerID, eventID string) error {
	owner, err := s.repo.EventOrganizer(ctx, eventID)
	if err != nil {
		return err
	}
	if owner != organizerID {
		return domain.ErrNotFound
	}
	return nil
}

func validOrderStatus(s domain.OrderStatus) bool {
	switch s {
	case domain.OrderAwaitingPayment, domain.OrderPaid, domain.OrderExpired,
		domain.OrderFailed, domain.OrderCancelled, domain.OrderNeedsRefund, domain.OrderRefunded:
		return true
	}
	return false
}
