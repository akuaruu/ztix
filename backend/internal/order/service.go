// Package order berisi OrderService, pengatur alur UC-07 Membeli Tiket.
//
// Pemetaan ke laporan UTS:
//
//	CreateOrder  -> SEQ-02 s.d. SEQ-08  (ACT-08, ACT-10)
//	Checkout     -> SEQ-14 s.d. SEQ-19  (ACT-11, ACT-12)
//	MarkPaid     -> SEQ-25 s.d. SEQ-31  (ACT-17, ACT-18, ACT-19)
//	MarkFailed   -> SEQ-32 s.d. SEQ-34  (ACT-21, ACT-22)
//	ExpireDue    -> UC-12 Melepas Hold Kedaluwarsa (dipanggil HoldExpiryJob)
package order

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"net/mail"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"ztix/internal/domain"
	"ztix/internal/idgen"
	"ztix/internal/inventory"
)

// ---------- Port (interface) yang dibutuhkan OrderService ----------

type TxRunner interface {
	WithinTx(ctx context.Context, fn func(ctx context.Context) error) error
}

type Repository interface {
	Insert(ctx context.Context, o domain.Order) error
	Get(ctx context.Context, id string) (domain.Order, error)
	GetForUpdate(ctx context.Context, id string) (domain.Order, error)
	UpdateStatus(ctx context.Context, id string, to domain.OrderStatus) error
	SetBuyerContact(ctx context.Context, id string, c Contact) error
	FindExpired(ctx context.Context, now time.Time, limit int) ([]string, error)
	// ClaimIdempotencyKey mencatat kunci untuk order yang akan dibuat, di dalam
	// transaksi yang sama dengan hold. Mengembalikan false bila kunci sudah
	// dimiliki order lain yang sudah commit. Klaim serentak dengan kunci yang
	// sama menunggu klaim pertama selesai, sehingga hanya satu yang menang.
	ClaimIdempotencyKey(ctx context.Context, buyerID, key, requestHash, orderID string) (bool, error)
	// FindIdempotencyKey mengembalikan order dan hash request untuk kunci, atau ErrNotFound.
	FindIdempotencyKey(ctx context.Context, buyerID, key string) (orderID, requestHash string, err error)
}

type Catalog interface {
	GetEvent(ctx context.Context, id string) (domain.Event, error)
	GetZone(ctx context.Context, id string) (domain.Zone, error)
	GetSeats(ctx context.Context, zoneID string, seatIDs []string) ([]domain.Seat, error)
	LockLayout(ctx context.Context, eventID string) error // AS-08
}

// PaymentStarter diimplementasikan payment.Service (SEQ-15).
type PaymentStarter interface {
	CreatePayment(ctx context.Context, o domain.Order, method domain.PaymentMethod) (domain.Payment, error)
}

// TicketIssuer diimplementasikan ticket.Service (SEQ-28).
type TicketIssuer interface {
	IssueTickets(ctx context.Context, o domain.Order) ([]domain.Ticket, error)
}

// Notifier diimplementasikan notification.Service (SEQ-31).
type Notifier interface {
	SendTickets(ctx context.Context, o domain.Order, tickets []domain.Ticket) error
}

// ZoneChangeNotifier diimplementasikan event.Service. Dipanggil setelah
// transaksi commit, tidak pernah di dalam WithinTx, agar cache peta kursi dan
// sisa kuota yang dilihat pembeli lain langsung diperbarui.
type ZoneChangeNotifier interface {
	ZoneChanged(ctx context.Context, eventID, zoneID string)
}

type nopZoneChanges struct{}

func (nopZoneChanges) ZoneChanged(context.Context, string, string) {}

type Contact struct {
	Name  string `json:"name"`
	Email string `json:"email"`
	Phone string `json:"phone"`
}

var phoneRe = regexp.MustCompile(`^\+?[0-9]{9,15}$`)

func (c Contact) Validate() error {
	if strings.TrimSpace(c.Name) == "" || len(c.Name) > 100 {
		return fmt.Errorf("%w: nama wajib diisi (maks 100 karakter)", domain.ErrInvalidInput)
	}
	if _, err := mail.ParseAddress(c.Email); err != nil {
		return fmt.Errorf("%w: email tidak valid", domain.ErrInvalidInput)
	}
	if !phoneRe.MatchString(c.Phone) {
		return fmt.Errorf("%w: nomor WhatsApp tidak valid", domain.ErrInvalidInput)
	}
	return nil
}

// ---------- OrderService ----------

type Service struct {
	tx           TxRunner
	orders       Repository
	catalog      Catalog
	inventories  map[domain.ZoneType]inventory.Service
	payments     PaymentStarter
	tickets      TicketIssuer
	notifier     Notifier
	changes      ZoneChangeNotifier
	feePerTicket int64
	now          func() time.Time
	log          *slog.Logger
}

type Deps struct {
	Tx           TxRunner
	Orders       Repository
	Catalog      Catalog
	Inventories  map[domain.ZoneType]inventory.Service
	Tickets      TicketIssuer
	Notifier     Notifier
	ZoneChanges  ZoneChangeNotifier // boleh nil
	FeePerTicket int64
	Now          func() time.Time
	Log          *slog.Logger
}

func NewService(d Deps) *Service {
	if d.Now == nil {
		d.Now = time.Now
	}
	if d.Log == nil {
		d.Log = slog.Default()
	}
	if d.ZoneChanges == nil {
		d.ZoneChanges = nopZoneChanges{}
	}
	return &Service{tx: d.Tx, orders: d.Orders, catalog: d.Catalog, inventories: d.Inventories,
		tickets: d.Tickets, notifier: d.Notifier, changes: d.ZoneChanges, feePerTicket: d.FeePerTicket, now: d.Now, log: d.Log}
}

// SetPaymentStarter dipasang setelah payment.Service dibuat. Dengan begitu
// OrderService dan PaymentService tidak saling meng-import (perbaikan temuan T3).
func (s *Service) SetPaymentStarter(p PaymentStarter) { s.payments = p }

// validateLimit = SEQ-03. Memeriksa jenis pilihan, jumlah, dan batas per order.
func validateLimit(ev domain.Event, z domain.Zone, sel domain.Selection) error {
	switch z.Type {
	case domain.ZoneSeated:
		if sel.Quantity != 0 {
			return domain.ErrSelectionMismatch
		}
		seen := map[string]bool{}
		for _, id := range sel.SeatIDs {
			if seen[id] {
				return fmt.Errorf("%w: kursi ganda dalam pilihan", domain.ErrInvalidInput)
			}
			seen[id] = true
		}
	case domain.ZoneStanding:
		if len(sel.SeatIDs) != 0 {
			return domain.ErrSelectionMismatch
		}
	}
	n := sel.Count()
	if n <= 0 {
		return domain.ErrEmptySelection
	}
	if n > ev.MaxTicketsPerOrder {
		return fmt.Errorf("%w (maks %d)", domain.ErrLimitExceeded, ev.MaxTicketsPerOrder)
	}
	return nil
}

// inventoryFor = SEQ-04. Memilih SeatInventory atau QuotaInventory.
func (s *Service) inventoryFor(z domain.Zone) (inventory.Service, error) {
	inv, ok := s.inventories[z.Type]
	if !ok {
		return nil, fmt.Errorf("inventory untuk zona %s belum dipasang", z.Type)
	}
	return inv, nil
}

// CreateOrder = SEQ-02 tanpa idempotency key. Dipakai test dan seed; klien HTTP
// sebaiknya memakai CreateOrderIdempotent.
func (s *Service) CreateOrder(ctx context.Context, buyerID, zoneID string, sel domain.Selection) (domain.Order, error) {
	return s.createOrder(ctx, buyerID, zoneID, sel, "", "")
}

var idemKeyRe = regexp.MustCompile(`^[A-Za-z0-9_-]{16,128}$`)

// errKeyTaken menandai klaim kunci yang kalah dari request lain. Tidak pernah
// keluar dari paket: pemanggil selalu menggantinya dengan order milik kunci itu.
var errKeyTaken = errors.New("idempotency key sudah diklaim")

// CreateOrderIdempotent = SEQ-02 dengan Idempotency-Key. Request ulang dengan
// kunci dan isi yang sama (klik ganda, retry jaringan, refresh) mengembalikan
// order yang sama tanpa menahan kursi atau kuota lagi. replayed bernilai true
// bila order sudah ada sebelumnya.
func (s *Service) CreateOrderIdempotent(ctx context.Context, buyerID, key, zoneID string, sel domain.Selection) (o domain.Order, replayed bool, err error) {
	if key == "" {
		o, err = s.CreateOrder(ctx, buyerID, zoneID, sel)
		return o, false, err
	}
	if !idemKeyRe.MatchString(key) {
		return domain.Order{}, false, fmt.Errorf("%w: Idempotency-Key harus 16-128 karakter huruf, angka, - atau _", domain.ErrInvalidInput)
	}
	hash := requestHash(zoneID, sel)
	if o, ok, err := s.replay(ctx, buyerID, key, hash); err != nil || ok {
		return o, ok, err
	}
	o, err = s.createOrder(ctx, buyerID, zoneID, sel, key, hash)
	if err == nil {
		return o, false, nil
	}
	// Hold bisa gagal karena request kembar dengan kunci yang sama baru saja
	// commit dan memegang kursinya. Dalam kasus itu jawab dengan order tersebut.
	if errors.Is(err, errKeyTaken) || errors.Is(err, domain.ErrSeatUnavailable) || errors.Is(err, domain.ErrQuotaInsufficient) {
		if prev, ok, rerr := s.replay(ctx, buyerID, key, hash); rerr != nil || ok {
			return prev, ok, rerr
		}
	}
	if errors.Is(err, errKeyTaken) {
		return domain.Order{}, false, fmt.Errorf("order untuk Idempotency-Key tidak ditemukan setelah klaim gagal")
	}
	return domain.Order{}, false, err
}

func (s *Service) replay(ctx context.Context, buyerID, key, hash string) (domain.Order, bool, error) {
	orderID, prevHash, err := s.orders.FindIdempotencyKey(ctx, buyerID, key)
	if errors.Is(err, domain.ErrNotFound) {
		return domain.Order{}, false, nil
	}
	if err != nil {
		return domain.Order{}, false, err
	}
	if prevHash != hash {
		return domain.Order{}, false, domain.ErrIdempotencyKeyReused
	}
	o, err := s.Get(ctx, buyerID, orderID)
	if err != nil {
		return domain.Order{}, false, err
	}
	return o, true, nil
}

// requestHash meringkas isi pesanan agar kunci yang sama tidak bisa dipakai
// untuk pesanan berbeda. Urutan kursi tidak berpengaruh.
func requestHash(zoneID string, sel domain.Selection) string {
	ids := append([]string(nil), sel.SeatIDs...)
	sort.Strings(ids)
	h := sha256.Sum256([]byte(zoneID + "|" + strings.Join(ids, ",") + "|" + strconv.Itoa(sel.Quantity)))
	return hex.EncodeToString(h[:])
}

// createOrder menahan semua kursi atau kuota sekaligus lalu membuat order
// AWAITING_PAYMENT dengan batas waktu sesuai durasi hold event.
func (s *Service) createOrder(ctx context.Context, buyerID, zoneID string, sel domain.Selection, idemKey, idemHash string) (domain.Order, error) {
	now := s.now()
	z, err := s.catalog.GetZone(ctx, zoneID)
	if err != nil {
		return domain.Order{}, err
	}
	ev, err := s.catalog.GetEvent(ctx, z.EventID)
	if err != nil {
		return domain.Order{}, err
	}
	if !ev.OnSale(now) {
		return domain.Order{}, domain.ErrEventNotOnSale
	}
	if err := validateLimit(ev, z, sel); err != nil {
		return domain.Order{}, err
	}
	inv, err := s.inventoryFor(z)
	if err != nil {
		return domain.Order{}, err
	}

	o := domain.Order{
		ID:            idgen.UUID(),
		Code:          idgen.OrderCode(now),
		BuyerID:       buyerID,
		EventID:       ev.ID,
		ZoneID:        z.ID,
		ZoneType:      z.Type,
		Status:        domain.OrderAwaitingPayment,
		CreatedAt:     now,
		HoldExpiresAt: now.Add(time.Duration(ev.HoldMinutes) * time.Minute),
	}
	if err := s.priceItems(ctx, &o, z, sel); err != nil {
		return domain.Order{}, err
	}

	err = s.tx.WithinTx(ctx, func(ctx context.Context) error {
		if idemKey != "" {
			// Klaim kunci sebelum hold, agar request kembar menunggu di sini dan
			// tidak ikut menahan kursi atau kuota.
			ok, err := s.orders.ClaimIdempotencyKey(ctx, buyerID, idemKey, idemHash, o.ID)
			if err != nil {
				return err
			}
			if !ok {
				return errKeyTaken
			}
		}
		res, err := inv.Hold(ctx, o) // SEQ-05
		if err != nil {
			return err
		}
		if !res.Success { // cabang else alt pertama (SEQ-10, SEQ-11)
			if z.Type == domain.ZoneSeated {
				return &domain.SeatUnavailableError{Seats: res.UnavailableSeats}
			}
			return domain.ErrQuotaInsufficient
		}
		return s.orders.Insert(ctx, o) // SEQ-07
	})
	if err != nil {
		return domain.Order{}, err
	}
	s.changes.ZoneChanged(ctx, o.EventID, o.ZoneID)
	return o, nil
}

func (s *Service) priceItems(ctx context.Context, o *domain.Order, z domain.Zone, sel domain.Selection) error {
	switch z.Type {
	case domain.ZoneSeated:
		seats, err := s.catalog.GetSeats(ctx, z.ID, sel.SeatIDs)
		if err != nil {
			return err
		}
		if len(seats) != len(sel.SeatIDs) {
			return &domain.SeatUnavailableError{Seats: missing(sel.SeatIDs, seats)}
		}
		for _, st := range seats {
			price := z.PriceRegular
			if st.Class == domain.SeatVIP {
				price = z.PriceVIP
			}
			o.Items = append(o.Items, domain.OrderItem{ID: idgen.UUID(), OrderID: o.ID, SeatID: st.ID, Price: price})
			o.Subtotal += price
		}
	case domain.ZoneStanding:
		for i := 0; i < sel.Quantity; i++ {
			o.Items = append(o.Items, domain.OrderItem{ID: idgen.UUID(), OrderID: o.ID, Price: z.Price})
			o.Subtotal += z.Price
		}
	}
	o.ServiceFee = s.feePerTicket * int64(len(o.Items))
	o.Total = o.Subtotal + o.ServiceFee
	return nil
}

func missing(want []string, got []domain.Seat) []string {
	have := map[string]bool{}
	for _, s := range got {
		have[s.ID] = true
	}
	var out []string
	for _, id := range want {
		if !have[id] {
			out = append(out, id)
		}
	}
	return out
}

// Get mengembalikan order milik pembeli.
func (s *Service) Get(ctx context.Context, buyerID, orderID string) (domain.Order, error) {
	o, err := s.orders.Get(ctx, orderID)
	if err != nil {
		return o, err
	}
	if o.BuyerID != buyerID {
		return domain.Order{}, domain.ErrNotFound // jangan bocorkan keberadaan order orang lain
	}
	return o, nil
}

// Checkout = SEQ-14. Menyimpan data pemesan lalu membuat transaksi di payment
// gateway dengan batas bayar = sisa waktu hold (AS-05).
func (s *Service) Checkout(ctx context.Context, buyerID, orderID string, c Contact, method domain.PaymentMethod) (domain.PaymentInstruction, error) {
	if err := c.Validate(); err != nil {
		return domain.PaymentInstruction{}, err
	}

	if !method.Valid() {
		return domain.PaymentInstruction{}, fmt.Errorf("%w: metode bayar", domain.ErrInvalidInput)
	}

	o, err := s.Get(ctx, buyerID, orderID)
	if err != nil {
		return domain.PaymentInstruction{}, err
	}

	if !o.IsHoldActive(s.now()) {
		return domain.PaymentInstruction{}, domain.ErrHoldExpired
	}

	if err := s.orders.SetBuyerContact(ctx, o.ID, c); err != nil {
		return domain.PaymentInstruction{}, err
	}

	o.BuyerName = c.Name
	o.BuyerEmail = c.Email
	o.BuyerPhone = c.Phone

	p, err := s.payments.CreatePayment(ctx, o, method) // SEQ-15
	if err != nil {
		return domain.PaymentInstruction{}, err
	}

	return p.Instruction, nil
}

// Cancel = alternative flow A3. Pembeli membatalkan sebelum membayar.
func (s *Service) Cancel(ctx context.Context, buyerID, orderID string) error {
	var changed *domain.Order
	err := s.tx.WithinTx(ctx, func(ctx context.Context) error {
		changed = nil
		o, err := s.orders.GetForUpdate(ctx, orderID)
		if err != nil {
			return err
		}
		if o.BuyerID != buyerID {
			return domain.ErrNotFound
		}
		if o.Status == domain.OrderCancelled {
			return nil // pembatalan ulang (klik ganda, retry) tidak mengubah apa pun
		}
		if o.Status != domain.OrderAwaitingPayment {
			return domain.ErrInvalidState
		}
		if err := s.release(ctx, o); err != nil {
			return err
		}
		changed = &o
		return s.orders.UpdateStatus(ctx, o.ID, domain.OrderCancelled)
	})
	s.zoneChanged(ctx, err, changed)
	return err
}

// zoneChanged memberi tahu perubahan kursi atau kuota setelah commit. Tidak
// dipanggil untuk transaksi yang gagal atau yang tidak mengubah apa pun.
func (s *Service) zoneChanged(ctx context.Context, err error, o *domain.Order) {
	if err == nil && o != nil {
		s.changes.ZoneChanged(ctx, o.EventID, o.ZoneID)
	}
}

// MarkPaid = SEQ-25. Idempoten: notifikasi yang sama dua kali tidak diproses
// ulang (FR-11). Menangani pembayaran yang datang setelah hold dilepas (E6).
func (s *Service) MarkPaid(ctx context.Context, orderID string) error {
	var paid domain.Order
	var issued []domain.Ticket
	var changed *domain.Order
	err := s.tx.WithinTx(ctx, func(ctx context.Context) error {
		changed = nil // transaksi bisa diulang; hanya hasil percobaan terakhir yang berlaku
		o, err := s.orders.GetForUpdate(ctx, orderID)
		if err != nil {
			return err
		}
		// REFUNDED ikut dianggap final: notifikasi lunas yang terlambat atau
		// dikirim ulang tidak boleh menahan ulang kursi untuk order yang
		// dananya sudah dikembalikan.
		final := o.Status == domain.OrderPaid || o.Status == domain.OrderNeedsRefund || o.Status == domain.OrderRefunded
		if !final {
			changed = &o
		}
		inv, err := s.inventoryFor(domain.Zone{Type: o.ZoneType})
		if err != nil {
			return err
		}
		switch o.Status {
		case domain.OrderPaid, domain.OrderNeedsRefund, domain.OrderRefunded:
			return nil // sudah diproses
		case domain.OrderAwaitingPayment:
			if err := inv.Confirm(ctx, o); err != nil { // SEQ-26
				if errors.Is(err, domain.ErrSeatUnavailable) {
					return s.needsRefund(ctx, inv, o, "kursi sudah diambil order lain setelah hold habis")
				}
				return err
			}
		default: // EXPIRED, FAILED, CANCELLED: pembayaran telat (E6, temuan T1)
			o.HoldExpiresAt = s.now().Add(2 * time.Minute)
			res, err := inv.Hold(ctx, o)
			if err != nil {
				return err
			}
			if !res.Success {
				return s.needsRefund(ctx, inv, o, "pembayaran masuk setelah hold dilepas dan kursi/kuota sudah terjual")
			}
			if err := inv.Confirm(ctx, o); err != nil {
				return err
			}
		}
		if err := s.orders.UpdateStatus(ctx, o.ID, domain.OrderPaid); err != nil { // SEQ-27
			return err
		}
		o.Status = domain.OrderPaid
		// AS-08: layout dikunci setelah tiket pertama terjual. UPDATE bersyarat
		// "WHERE NOT layout_locked" tidak mengunci baris event setelah kali pertama.
		if err := s.catalog.LockLayout(ctx, o.EventID); err != nil {
			return err
		}
		tickets, err := s.tickets.IssueTickets(ctx, o) // SEQ-28 s.d. SEQ-30
		if err != nil {
			return err
		}
		paid, issued = o, tickets
		return nil
	})
	s.zoneChanged(ctx, err, changed)
	if err != nil {
		return err
	}
	if len(issued) > 0 {
		// SEQ-31. Gagal kirim tidak membatalkan pembayaran; tiket tetap ada di akun.
		if err := s.notifier.SendTickets(ctx, paid, issued); err != nil {
			s.log.Error("gagal mengirim e-ticket", "order", paid.Code, "err", err)
		}
	}
	return nil
}

func (s *Service) needsRefund(ctx context.Context, inv inventory.Service, o domain.Order, reason string) error {
	if o.Status == domain.OrderAwaitingPayment {
		if err := inv.Release(ctx, o); err != nil {
			return err
		}
	}
	s.log.Warn("order perlu refund manual", "order", o.Code, "alasan", reason)
	return s.orders.UpdateStatus(ctx, o.ID, domain.OrderNeedsRefund)
}

// MarkFailed = SEQ-32. Dipanggil untuk status expire, deny, cancel dari
// payment gateway, dan oleh HoldExpiryJob.
func (s *Service) MarkFailed(ctx context.Context, orderID string, to domain.OrderStatus) error {
	if to != domain.OrderExpired && to != domain.OrderFailed {
		return domain.ErrInvalidInput
	}
	var changed *domain.Order
	err := s.tx.WithinTx(ctx, func(ctx context.Context) error {
		changed = nil
		o, err := s.orders.GetForUpdate(ctx, orderID)
		if err != nil {
			return err
		}
		if o.Status == domain.OrderPaid && to == domain.OrderFailed {
			// Xendit mencatat status bisa berbalik dari SETTLEMENT ke DENY karena
			// reversal dari penyedia pembayaran. Jangan batalkan tiket otomatis;
			// tandai untuk ditinjau admin.
			s.log.Warn("pembayaran lunas dibalik menjadi gagal, perlu ditinjau admin", "order", o.Code)
			return nil
		}
		if o.Status != domain.OrderAwaitingPayment {
			return nil // sudah final, abaikan (idempoten)
		}
		if err := s.release(ctx, o); err != nil { // SEQ-33
			return err
		}
		changed = &o
		return s.orders.UpdateStatus(ctx, o.ID, to) // SEQ-34
	})
	s.zoneChanged(ctx, err, changed)
	return err
}

func (s *Service) release(ctx context.Context, o domain.Order) error {
	inv, err := s.inventoryFor(domain.Zone{Type: o.ZoneType})
	if err != nil {
		return err
	}
	return inv.Release(ctx, o)
}

// ExpireDue = UC-12. Melepas order yang hold-nya sudah lewat. Mengembalikan
// jumlah order yang dikedaluwarsakan.
func (s *Service) ExpireDue(ctx context.Context, limit int) (int, error) {
	now := s.now()
	ids, err := s.orders.FindExpired(ctx, now, limit)
	if err != nil {
		return 0, err
	}
	n := 0
	for _, id := range ids {
		if err := s.MarkFailed(ctx, id, domain.OrderExpired); err != nil {
			s.log.Error("gagal melepas hold", "order", id, "err", err)
			continue
		}
		n++
	}
	return n, nil
}
