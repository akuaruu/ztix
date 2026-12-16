package payment

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"net/url"
	"strings"
	"time"

	"ztix/internal/domain"
	"ztix/internal/idgen"
)

type Repository interface {
	// Reserve menyisipkan pembayaran PENDING dengan Ready = false sebelum gateway
	// dipanggil. Mengembalikan false bila order sudah punya pembayaran PENDING
	// (index unik payments_one_pending_idx), termasuk reservasi checkout lain.
	Reserve(ctx context.Context, p domain.Payment) (bool, error)
	// Complete mengisi hasil charge ke reservasi dan menandainya siap.
	Complete(ctx context.Context, p domain.Payment) error
	// Discard menghapus reservasi yang belum siap, misalnya karena charge gagal.
	Discard(ctx context.Context, paymentID string) error
	// DiscardStale menghapus reservasi yang belum siap dan lebih tua dari age,
	// yaitu sisa proses yang berhenti di tengah jalan. Mengembalikan true bila ada yang dihapus.
	DiscardStale(ctx context.Context, orderID string, age time.Duration) (bool, error)
	PendingByOrder(ctx context.Context, orderID string) (domain.Payment, error)
	OrderRefByCode(ctx context.Context, code string) (orderID string, total int64, err error)
	UpdateLatestStatus(ctx context.Context, orderID string, st domain.PaymentStatus, paidAt *time.Time) error
	LogNotification(ctx context.Context, code, status string, valid bool, payload []byte) error
}

type OrderSettler interface {
	MarkPaid(ctx context.Context, orderID string) error
	MarkFailed(ctx context.Context, orderID string, to domain.OrderStatus) error
}

type Service struct {
	gw            GatewayClient
	repo          Repository
	settler       OrderSettler
	webhookToken  string
	publicBaseURL string
	now           func() time.Time
	log           *slog.Logger
}

func NewService(gw GatewayClient, repo Repository, settler OrderSettler, webhookToken, publicBaseURL string, log *slog.Logger) *Service {
	if log == nil {
		log = slog.Default()
	}
	return &Service{
		gw: gw, repo: repo, settler: settler, webhookToken: webhookToken,
		publicBaseURL: strings.TrimRight(publicBaseURL, "/"), now: time.Now, log: log,
	}
}

// staleReservation lebih lama dari batas waktu HTTP klien Xendit (15 detik),
// sehingga reservasi yang masih diproses tidak pernah dianggap basi.
const staleReservation = time.Minute

// CreatePayment = SEQ-15/SEQ-16. Batas bayar = sisa waktu hold (AS-05).
//
// Idempoten dan aman untuk checkout paralel. Xendit Payments API v3 tidak punya
// header idempotency, sehingga jaminannya ada di sini: sebelum memanggil
// gateway, checkout harus memenangkan reservasi baris PENDING. Checkout lain
// untuk order yang sama mendapat pembayaran yang sudah siap, atau
// ErrPaymentInProgress selama reservasi masih diproses. Dengan begitu satu
// order tidak pernah menampilkan dua kode bayar.
func (s *Service) CreatePayment(ctx context.Context, o domain.Order, method domain.PaymentMethod) (domain.Payment, error) {
	if err := CheckAmount(method, o.Total); err != nil {
		return domain.Payment{}, err
	}
	for attempt := 0; attempt < 3; attempt++ {
		p, err := s.repo.PendingByOrder(ctx, o.ID)
		switch {
		case err == nil:
			if p.Method != method {
				return domain.Payment{}, fmt.Errorf("%w: metode bayar sudah dipilih, batalkan order untuk menggantinya", domain.ErrInvalidState)
			}
			if p.Ready {
				return p, nil
			}
			// Reservasi milik checkout lain. Hapus hanya bila sudah basi.
			removed, err := s.repo.DiscardStale(ctx, o.ID, staleReservation)
			if err != nil {
				return domain.Payment{}, err
			}
			if !removed {
				return domain.Payment{}, domain.ErrPaymentInProgress
			}
			continue
		case !errors.Is(err, domain.ErrNotFound):
			return domain.Payment{}, err
		}

		res := domain.Payment{
			ID: idgen.UUID(), OrderID: o.ID, Method: method, Amount: o.Total,
			Status: domain.PaymentPending, ExpiresAt: o.HoldExpiresAt,
		}
		won, err := s.repo.Reserve(ctx, res)
		if err != nil {
			return domain.Payment{}, err
		}
		if !won {
			continue // checkout lain baru saja mereservasi; baca ulang
		}
		// Setelah reservasi dimenangkan, charge dan penyimpanannya diselesaikan
		// walaupun pembeli menutup koneksi, agar reservasi tidak tertinggal.
		return s.charge(context.WithoutCancel(ctx), o, res)
	}
	return domain.Payment{}, domain.ErrPaymentInProgress
}

func (s *Service) charge(ctx context.Context, o domain.Order, p domain.Payment) (domain.Payment, error) {
	method := p.Method
	now := s.now()
	res, err := s.gw.Charge(ctx, ChargeRequest{
		OrderCode:     o.Code,
		CustomerName:  o.BuyerName,
		Amount:        o.Total,
		Method:        method,
		ExpiryMinutes: o.RemainingHoldMinutes(now),
		OrderTime:     now,
		ReturnURL:     s.publicBaseURL + "/orders/" + url.PathEscape(o.ID),
	})
	if err != nil {
		// Reservasi dilepas agar pembeli bisa mencoba lagi atau memilih metode lain.
		// Bila charge sebenarnya sempat dibuat di Xendit (misalnya timeout), kode
		// bayarnya tidak pernah ditampilkan ke pembeli, jadi tidak ada risiko bayar ganda.
		if derr := s.repo.Discard(ctx, p.ID); derr != nil {
			s.log.Error("gagal melepas reservasi pembayaran", "order", o.Code, "err", derr)
		}
		if errors.Is(err, domain.ErrInvalidInput) {
			return domain.Payment{}, err
		}
		// Detail dari gateway hanya untuk log. Nama dan kontak pembeli tidak dicatat.
		s.log.Error("charge gagal", "order", o.Code, "method", method, "err", err)
		return domain.Payment{}, fmt.Errorf("%w: pembayaran belum bisa dibuat, coba lagi atau pilih metode lain", domain.ErrGatewayUnavailable)
	}

	p.GatewayRef = res.GatewayRef
	p.Instruction = res.Instruction
	if !res.Instruction.ExpiresAt.IsZero() {
		p.ExpiresAt = res.Instruction.ExpiresAt
	}
	p.Ready = true
	if err := s.repo.Complete(ctx, p); err != nil {
		return domain.Payment{}, err
	}
	return p, nil
}

// Notification adalah subset payload webhook Xendit Payments API v3.
type Notification struct {
	Event string `json:"event"`
	Data  struct {
		PaymentID        string  `json:"payment_id"`
		PaymentRequestID string  `json:"payment_request_id"`
		ReferenceID      string  `json:"reference_id"`
		Currency         string  `json:"currency"`
		RequestAmount    float64 `json:"request_amount"`
		Status           string  `json:"status"`
		Captures         []struct {
			CaptureAmount float64 `json:"capture_amount"`
		} `json:"captures"`
	} `json:"data"`
}

// VerifyCallbackToken memeriksa header x-callback-token dari Xendit dengan waktu konstan.
func VerifyCallbackToken(got, want string) bool {
	if want == "" || got == "" {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(got), []byte(want)) == 1
}

type outcome int

const (
	outcomeIgnore outcome = iota
	outcomePaid
	outcomeExpired
	outcomeFailed
)

// classify memetakan event webhook v3 yang terdokumentasi. Event lain
// (misalnya payment.authorization atau refund.*) cukup dijawab 200 OK.
func classify(n Notification) (outcome, domain.PaymentStatus) {
	switch n.Event {
	case "payment.capture":
		// Lunas hanya bila status pembayaran SUCCEEDED.
		if n.Data.Status == "SUCCEEDED" {
			return outcomePaid, domain.PaymentSettlement
		}
		return outcomeIgnore, domain.PaymentPending
	case "payment_request.expiry", "payment.expiry":
		return outcomeExpired, domain.PaymentExpire
	case "payment.failure":
		return outcomeFailed, domain.PaymentDeny
	default:
		return outcomeIgnore, domain.PaymentPending
	}
}

// paidAmount mengutamakan nominal yang benar-benar di-capture.
func paidAmount(n Notification) float64 {
	var sum float64
	for _, c := range n.Data.Captures {
		sum += c.CaptureAmount
	}
	if sum > 0 {
		return sum
	}
	return n.Data.RequestAmount
}

func amountMatches(amt float64, total int64) bool {
	return amt > 0 && math.Trunc(amt) == amt && int64(amt) == total
}

// HandleNotification = SEQ-23 s.d. SEQ-34.
func (s *Service) HandleNotification(ctx context.Context, callbackToken string, raw []byte) error {
	var n Notification
	if err := json.Unmarshal(raw, &n); err != nil {
		return fmt.Errorf("%w: payload", domain.ErrInvalidInput)
	}
	orderCode := n.Data.ReferenceID

	valid := VerifyCallbackToken(callbackToken, s.webhookToken)
	if err := s.repo.LogNotification(ctx, orderCode, n.Event, valid, raw); err != nil {
		s.log.Error("gagal mencatat notifikasi", "err", err)
	}
	if !valid {
		s.log.Warn("notifikasi dengan x-callback-token tidak valid ditolak", "order", orderCode, "event", n.Event)
		return domain.ErrInvalidSignature
	}

	out, pst := classify(n)
	if out == outcomeIgnore {
		return nil
	}
	if orderCode == "" {
		return fmt.Errorf("%w: reference_id kosong", domain.ErrInvalidInput)
	}
	if n.Data.Currency != "" && n.Data.Currency != "IDR" {
		s.log.Warn("mata uang notifikasi tidak dikenal", "order", orderCode, "currency", n.Data.Currency)
		return domain.ErrAmountMismatch
	}

	orderID, total, err := s.repo.OrderRefByCode(ctx, orderCode)
	if err != nil {
		return err
	}

	amt := paidAmount(n)
	if out == outcomePaid && !amountMatches(amt, total) {
		s.log.Warn("nominal notifikasi tidak cocok", "order", orderCode, "got", amt, "total", total)
		return domain.ErrAmountMismatch
	}
	if out != outcomePaid && amt > 0 && !amountMatches(amt, total) {
		s.log.Warn("nominal notifikasi tidak cocok", "order", orderCode, "got", amt, "total", total)
		return domain.ErrAmountMismatch
	}

	now := s.now()
	switch out {
	case outcomePaid:
		if err := s.repo.UpdateLatestStatus(ctx, orderID, pst, &now); err != nil {
			return err
		}
		return s.settler.MarkPaid(ctx, orderID)
	case outcomeExpired:
		if err := s.repo.UpdateLatestStatus(ctx, orderID, pst, nil); err != nil {
			return err
		}
		return s.settler.MarkFailed(ctx, orderID, domain.OrderExpired)
	case outcomeFailed:
		if err := s.repo.UpdateLatestStatus(ctx, orderID, pst, nil); err != nil {
			return err
		}
		return s.settler.MarkFailed(ctx, orderID, domain.OrderFailed)
	}
	return nil
}
