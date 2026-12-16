// Package domain berisi entity dan aturan bisnis inti ZTix.
// Nama dan atribut mengikuti Domain Class Diagram pada laporan UTS (Gambar 7.1).
package domain

import (
	"errors"
	"time"
)

// ---------- Enum ----------

type Role string

const (
	RoleBuyer        Role = "BUYER"
	RoleOrganizer    Role = "ORGANIZER"
	RoleAdmin        Role = "ADMIN"
	RoleCheckInStaff Role = "CHECKIN_STAFF"
)

type EventStatus string

const (
	EventDraft         EventStatus = "DRAFT"
	EventPendingReview EventStatus = "PENDING_REVIEW"
	EventPublished     EventStatus = "PUBLISHED" // "Tayang" di laporan
	EventFinished      EventStatus = "FINISHED"
)

type ZoneType string

const (
	ZoneSeated   ZoneType = "SEATED"   // zona kursi bernomor
	ZoneStanding ZoneType = "STANDING" // zona berdiri berbasis kuota
)

type SeatClass string

const (
	SeatRegular SeatClass = "REGULAR"
	SeatVIP     SeatClass = "VIP"
)

type SeatStatus string

const (
	SeatAvailable SeatStatus = "AVAILABLE"
	SeatHeld      SeatStatus = "HELD"
	SeatSold      SeatStatus = "SOLD"
	SeatBlocked   SeatStatus = "BLOCKED"
)

// OrderStatus. Padanan di laporan: Menunggu Pembayaran, Lunas, Kedaluwarsa,
// Gagal, Dibatalkan, Perlu Refund, Sudah Direfund.
type OrderStatus string

const (
	OrderAwaitingPayment OrderStatus = "AWAITING_PAYMENT"
	OrderPaid            OrderStatus = "PAID"
	OrderExpired         OrderStatus = "EXPIRED"
	OrderFailed          OrderStatus = "FAILED"
	OrderCancelled       OrderStatus = "CANCELLED"
	OrderNeedsRefund     OrderStatus = "NEEDS_REFUND"
	// OrderRefunded: admin sudah mengembalikan dana order NEEDS_REFUND lewat
	// dashboard Xendit dan mencatat nomor referensinya (T1, W-03). Status akhir.
	OrderRefunded OrderStatus = "REFUNDED"
)

type PaymentStatus string

const (
	PaymentPending    PaymentStatus = "PENDING"
	PaymentSettlement PaymentStatus = "SETTLEMENT"
	PaymentExpire     PaymentStatus = "EXPIRE"
	PaymentDeny       PaymentStatus = "DENY"
	PaymentCancel     PaymentStatus = "CANCEL"
)

type PaymentMethod string

const (
	MethodBCAVA     PaymentMethod = "BCA_VA"
	MethodBNIVA     PaymentMethod = "BNI_VA"
	MethodBRIVA     PaymentMethod = "BRI_VA"
	MethodMandiriVA PaymentMethod = "MANDIRI_VA"
	MethodQRIS      PaymentMethod = "QRIS"
	MethodShopeePay PaymentMethod = "SHOPEEPAY"
)

// Valid: kartu kredit/debit sengaja tidak didukung karena Xendit v3 meminta
// nomor kartu mentah lewat server merchant (cakupan PCI DSS).
func (m PaymentMethod) Valid() bool {
	switch m {
	case MethodBCAVA, MethodBNIVA, MethodBRIVA, MethodMandiriVA, MethodQRIS, MethodShopeePay:
		return true
	}
	return false
}

type TicketStatus string

const (
	TicketActive    TicketStatus = "ACTIVE"
	TicketUsed      TicketStatus = "USED"
	TicketCancelled TicketStatus = "CANCELLED"
)

// ---------- Aturan bisnis (AS-04, FR-03) ----------

const (
	HoldMinutesDefault = 15
	HoldMinutesMin     = 10
	HoldMinutesMax     = 30

	MaxTicketsPerOrderDefault = 4
	MaxTicketsPerOrderLimit   = 10
)

// ---------- Entity ----------

type User struct {
	ID            string
	Name          string
	Email         string
	Phone         string
	Role          Role
	PasswordHash  string
	GoogleSubject string
	Verified      bool // penyelenggara harus diverifikasi admin (FR-02)
	CreatedAt     time.Time
}

type Event struct {
	ID                 string
	OrganizerID        string
	Title              string
	VenueName          string
	StartAt            time.Time
	SalesStart         time.Time
	SalesEnd           time.Time
	Status             EventStatus
	MaxTicketsPerOrder int
	HoldMinutes        int
	LayoutLocked       bool // AS-08: true setelah tiket pertama terjual
	// VenueCapacity adalah kapasitas izin venue. Total kursi dan kuota berdiri
	// semua zona tidak boleh melebihinya. Nil hanya untuk event lama yang dibuat
	// sebelum migrasi 0007; event itu tidak divalidasi kapasitasnya.
	VenueCapacity *int

	// Diturunkan saat dibaca, tidak disimpan di tabel events.
	MinPrice          *int64     // harga tiket termurah yang dijual, nil bila belum ada zona
	BannerUpdatedAt   *time.Time // nil bila event belum punya banner
	VenueMapUpdatedAt *time.Time // nil bila event belum punya denah
}

// StagePosition adalah sisi grid zona kursi tempat panggung berada, agar peta
// kursi menggambar panggung sesuai bentuk venue. NONE untuk zona tanpa
// panggung yang terlihat, misalnya tribun samping.
type StagePosition string

const (
	StageTop    StagePosition = "TOP"
	StageBottom StagePosition = "BOTTOM"
	StageLeft   StagePosition = "LEFT"
	StageRight  StagePosition = "RIGHT"
	StageNone   StagePosition = "NONE"
)

func (p StagePosition) Valid() bool {
	switch p {
	case StageTop, StageBottom, StageLeft, StageRight, StageNone:
		return true
	}
	return false
}

// VenueCapacityMax adalah batas atas kapasitas izin venue yang diterima.
const VenueCapacityMax = 1_000_000

// StageArea adalah bagian panggung di dalam grid zona kursi (sel S), dalam
// bentuk persegi panjang. Row dan Col dihitung dari 0, sama dengan gridRow
// dan gridCol kursi. Dipakai untuk panggung tengah, catwalk, atau B-stage.
type StageArea struct {
	Row  int `json:"row"`
	Col  int `json:"col"`
	Rows int `json:"rows"`
	Cols int `json:"cols"`
}

// MaxStageAreas membatasi jumlah persegi panggung per zona agar layout tetap
// terbaca dan kolom JSON-nya kecil.
const MaxStageAreas = 10

// OnSale: event tayang dan sedang dalam periode penjualan.
func (e Event) OnSale(now time.Time) bool {
	return e.Status == EventPublished && !now.Before(e.SalesStart) && now.Before(e.SalesEnd)
}

type Zone struct {
	ID      string
	EventID string
	Name    string
	Type    ZoneType
	// SEATED
	Rows          int
	Columns       int
	PriceRegular  int64 // rupiah
	PriceVIP      int64
	StagePosition StagePosition
	StageAreas    []StageArea // panggung di dalam grid, kosong bila tidak ada sel S
	// STANDING
	Capacity  int
	HeldCount int
	SoldCount int
	Price     int64
}

func (z Zone) RemainingQuota() int { return z.Capacity - z.HeldCount - z.SoldCount }

type Seat struct {
	ID          string
	ZoneID      string
	RowLabel    string
	Number      int
	Class       SeatClass
	Status      SeatStatus
	HeldByOrder string
	HeldUntil   *time.Time
}

// EffectiveStatus menerapkan "lazy expiry" (perbaikan temuan T4):
// kursi HELD yang held_until-nya sudah lewat dianggap AVAILABLE.
func (s Seat) EffectiveStatus(now time.Time) SeatStatus {
	if s.Status == SeatHeld && s.HeldUntil != nil && !s.HeldUntil.After(now) {
		return SeatAvailable
	}
	return s.Status
}

type Order struct {
	ID            string
	Code          string // dipakai sebagai order_id di payment gateway
	BuyerID       string
	BuyerName     string
	BuyerEmail    string
	BuyerPhone    string
	EventID       string
	ZoneID        string
	ZoneType      ZoneType
	Status        OrderStatus
	Items         []OrderItem
	Subtotal      int64
	ServiceFee    int64
	Total         int64
	CreatedAt     time.Time
	HoldExpiresAt time.Time
}

func (o Order) IsHoldActive(now time.Time) bool {
	return o.Status == OrderAwaitingPayment && now.Before(o.HoldExpiresAt)
}

// RemainingHoldMinutes dibulatkan ke bawah, minimal 1. Dipakai sebagai
// expiryMinutes saat membuat transaksi (AS-05).
func (o Order) RemainingHoldMinutes(now time.Time) int {
	m := int(o.HoldExpiresAt.Sub(now) / time.Minute)
	if m < 1 {
		return 1
	}
	return m
}

func (o Order) SeatIDs() []string {
	ids := make([]string, 0, len(o.Items))
	for _, it := range o.Items {
		if it.SeatID != "" {
			ids = append(ids, it.SeatID)
		}
	}
	return ids
}

type OrderItem struct {
	ID      string
	OrderID string
	SeatID  string // kosong untuk zona berdiri
	Price   int64
}

type Payment struct {
	ID          string
	OrderID     string
	Method      PaymentMethod
	GatewayRef  string
	Amount      int64
	Status      PaymentStatus
	Instruction PaymentInstruction
	ExpiresAt   time.Time
	PaidAt      *time.Time
	// Ready false berarti baris ini baru reservasi: charge ke gateway sedang
	// berjalan dan instruksi bayar belum ada. Reservasi mencegah dua checkout
	// paralel membuat dua kode bayar untuk satu order.
	Ready bool
}

// PaymentInstruction ditampilkan ke pembeli (temuan T5: tipe data eksplisit).
type PaymentInstruction struct {
	Method     PaymentMethod `json:"method"`
	VANumber   string        `json:"vaNumber,omitempty"`
	Bank       string        `json:"bank,omitempty"`
	QRString   string        `json:"qrString,omitempty"`
	QRImage    string        `json:"qrImageUrl,omitempty"`
	PaymentURL string        `json:"paymentUrl,omitempty"`
	Amount     int64         `json:"amount"`
	ExpiresAt  time.Time     `json:"expiresAt"`
}

type Ticket struct {
	ID          string
	OrderItemID string
	OrderID     string
	EventID     string
	ZoneName    string
	SeatLabel   string
	QRToken     string
	Status      TicketStatus
	IssuedAt    time.Time
	CheckedInAt *time.Time
}

// Selection adalah pilihan pembeli: daftar kursi (zona kursi) atau jumlah (zona berdiri).
type Selection struct {
	SeatIDs  []string `json:"seatIds,omitempty"`
	Quantity int      `json:"quantity,omitempty"`
}

func (s Selection) Count() int {
	if len(s.SeatIDs) > 0 {
		return len(s.SeatIDs)
	}
	return s.Quantity
}

type HoldResult struct {
	Success          bool
	UnavailableSeats []string
}

// ---------- Error domain ----------

var (
	ErrNotFound           = errors.New("not found")
	ErrForbidden          = errors.New("forbidden")
	ErrEventNotOnSale     = errors.New("event tidak sedang dijual")
	ErrLimitExceeded      = errors.New("jumlah tiket melebihi batas per order")
	ErrEmptySelection     = errors.New("pilihan kursi atau jumlah tiket kosong")
	ErrSelectionMismatch  = errors.New("pilihan tidak sesuai jenis zona")
	ErrSeatUnavailable    = errors.New("kursi tidak tersedia")
	ErrQuotaInsufficient  = errors.New("kuota tidak cukup")
	ErrHoldExpired        = errors.New("waktu hold sudah habis")
	ErrInvalidState       = errors.New("status order tidak valid untuk aksi ini")
	ErrInvalidSignature   = errors.New("tanda tangan notifikasi tidak valid")
	ErrAmountMismatch     = errors.New("nominal notifikasi tidak sesuai order")
	ErrInvalidInput       = errors.New("input tidak valid")
	ErrGatewayUnavailable = errors.New("payment gateway tidak bisa memproses transaksi")
	ErrTicketAlreadyUsed  = errors.New("tiket sudah dipakai")
	ErrTicketWrongEvent   = errors.New("tiket bukan untuk event ini")
	ErrInvalidCredentials = errors.New("email atau password salah")
	ErrEmailTaken         = errors.New("email sudah terdaftar")
	// ErrIdempotencyKeyReused: Idempotency-Key yang sama dikirim dengan isi pesanan berbeda.
	ErrIdempotencyKeyReused = errors.New("Idempotency-Key sudah dipakai untuk pesanan lain")
	// ErrPaymentInProgress: checkout lain untuk order yang sama sedang membuat kode bayar.
	ErrPaymentInProgress = errors.New("pembayaran sedang dibuat, tunggu sebentar lalu muat ulang")
	// ErrStorageUnavailable: bucket gambar belum dikonfigurasi atau tidak bisa dihubungi.
	ErrStorageUnavailable = errors.New("penyimpanan gambar sedang tidak tersedia")
)

// SeatUnavailableError membawa daftar kursi yang gagal ditahan (SEQ-11).
type SeatUnavailableError struct{ Seats []string }

func (e *SeatUnavailableError) Error() string { return ErrSeatUnavailable.Error() }
func (e *SeatUnavailableError) Unwrap() error { return ErrSeatUnavailable }
