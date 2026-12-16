package payment

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"ztix/internal/domain"
)

const testToken = "tok-0123456789abcdef0123456789abcdef"

// webhook menyusun payload bergaya webhook Xendit v3 (payment.capture dsb.)
// khusus untuk test. Kode produksi tidak punya pembuat notifikasi palsu.
func webhook(event, code, status string, amount float64, captured float64) []byte {
	var n Notification
	n.Event = event
	n.Data.ReferenceID = code
	n.Data.PaymentRequestID = "pr-1"
	n.Data.Currency = "IDR"
	n.Data.RequestAmount = amount
	n.Data.Status = status
	if captured > 0 {
		n.Data.Captures = append(n.Data.Captures, struct {
			CaptureAmount float64 `json:"capture_amount"`
		}{captured})
	}
	b, _ := json.Marshal(n)
	return b
}

type memRepo struct {
	orderID string
	total   int64
	status  domain.PaymentStatus
	logs    int
	pending *domain.Payment
	// staleOK membuat DiscardStale menganggap reservasi yang ada sudah basi.
	staleOK bool
}

// Reserve meniru index unik payments_one_pending_idx: satu PENDING per order.
func (m *memRepo) Reserve(_ context.Context, p domain.Payment) (bool, error) {
	if m.pending != nil && m.pending.OrderID == p.OrderID {
		return false, nil
	}
	p.Ready = false
	m.pending = &p
	return true, nil
}
func (m *memRepo) Complete(_ context.Context, p domain.Payment) error {
	if m.pending == nil || m.pending.ID != p.ID || m.pending.Ready {
		return domain.ErrNotFound
	}
	m.pending = &p
	return nil
}
func (m *memRepo) Discard(_ context.Context, id string) error {
	if m.pending != nil && m.pending.ID == id && !m.pending.Ready {
		m.pending = nil
	}
	return nil
}
func (m *memRepo) DiscardStale(_ context.Context, orderID string, _ time.Duration) (bool, error) {
	if m.staleOK && m.pending != nil && m.pending.OrderID == orderID && !m.pending.Ready {
		m.pending = nil
		return true, nil
	}
	return false, nil
}
func (m *memRepo) PendingByOrder(_ context.Context, orderID string) (domain.Payment, error) {
	if m.pending == nil || m.pending.OrderID != orderID {
		return domain.Payment{}, domain.ErrNotFound
	}
	return *m.pending, nil
}
func (m *memRepo) OrderRefByCode(_ context.Context, code string) (string, int64, error) {
	if code != "ZTX-1" {
		return "", 0, domain.ErrNotFound
	}
	return m.orderID, m.total, nil
}
func (m *memRepo) UpdateLatestStatus(_ context.Context, _ string, st domain.PaymentStatus, _ *time.Time) error {
	m.status = st
	return nil
}
func (m *memRepo) LogNotification(context.Context, string, string, bool, []byte) error {
	m.logs++
	return nil
}

type memSettler struct {
	paid, failed int
	lastTo       domain.OrderStatus
}

func (s *memSettler) MarkPaid(context.Context, string) error { s.paid++; return nil }
func (s *memSettler) MarkFailed(_ context.Context, _ string, to domain.OrderStatus) error {
	s.failed++
	s.lastTo = to
	return nil
}

type gatewayFunc func(context.Context, ChargeRequest) (ChargeResult, error)

func (f gatewayFunc) Charge(ctx context.Context, r ChargeRequest) (ChargeResult, error) {
	return f(ctx, r)
}

func TestHandleNotification(t *testing.T) {
	repo := &memRepo{orderID: "o1", total: 42000}
	st := &memSettler{}
	svc := NewService(nil, repo, st, testToken, "https://ztix.example", nil)
	ctx := context.Background()
	paid := webhook("payment.capture", "ZTX-1", "SUCCEEDED", 42000, 42000)

	// Token salah atau kosong ditolak (E5) dan tetap dicatat untuk audit.
	for _, tok := range []string{"salah", ""} {
		if err := svc.HandleNotification(ctx, tok, paid); !errors.Is(err, domain.ErrInvalidSignature) {
			t.Fatalf("token %q harus ErrInvalidSignature, dapat %v", tok, err)
		}
	}
	if st.paid != 0 || repo.logs != 2 {
		t.Fatal("notifikasi palsu tidak boleh diproses")
	}
	// Nominal capture berbeda ditolak walaupun request_amount cocok.
	if err := svc.HandleNotification(ctx, testToken, webhook("payment.capture", "ZTX-1", "SUCCEEDED", 42000, 1000)); !errors.Is(err, domain.ErrAmountMismatch) {
		t.Fatalf("harus ErrAmountMismatch, dapat %v", err)
	}
	// Capture yang belum SUCCEEDED diabaikan.
	if err := svc.HandleNotification(ctx, testToken, webhook("payment.capture", "ZTX-1", "PENDING", 42000, 42000)); err != nil || st.paid != 0 {
		t.Fatalf("capture non-SUCCEEDED harus diabaikan, err=%v paid=%d", err, st.paid)
	}
	// Lunas sah.
	if err := svc.HandleNotification(ctx, testToken, paid); err != nil {
		t.Fatal(err)
	}
	if st.paid != 1 || repo.status != domain.PaymentSettlement {
		t.Fatal("payment.capture SUCCEEDED harus memanggil MarkPaid")
	}
	// Kedaluwarsa.
	if err := svc.HandleNotification(ctx, testToken, webhook("payment_request.expiry", "ZTX-1", "EXPIRED", 42000, 0)); err != nil {
		t.Fatal(err)
	}
	if st.failed != 1 || st.lastTo != domain.OrderExpired {
		t.Fatal("expiry harus memanggil MarkFailed(EXPIRED)")
	}
	// Gagal.
	if err := svc.HandleNotification(ctx, testToken, webhook("payment.failure", "ZTX-1", "FAILED", 42000, 0)); err != nil {
		t.Fatal(err)
	}
	if st.lastTo != domain.OrderFailed {
		t.Fatal("payment.failure harus memanggil MarkFailed(FAILED)")
	}
}

func TestHandleNotificationRejectsOtherCurrency(t *testing.T) {
	repo := &memRepo{orderID: "o1", total: 42000}
	svc := NewService(nil, repo, &memSettler{}, testToken, "", nil)
	var n Notification
	_ = json.Unmarshal(webhook("payment.capture", "ZTX-1", "SUCCEEDED", 42000, 42000), &n)
	n.Data.Currency = "USD"
	raw, _ := json.Marshal(n)
	if err := svc.HandleNotification(context.Background(), testToken, raw); !errors.Is(err, domain.ErrAmountMismatch) {
		t.Fatalf("mata uang selain IDR harus ditolak, dapat %v", err)
	}
}

func TestClassify(t *testing.T) {
	cases := []struct {
		event, status string
		want          outcome
	}{
		{"payment.capture", "SUCCEEDED", outcomePaid},
		{"payment.capture", "PENDING", outcomeIgnore},
		{"payment.authorization", "AUTHORIZED", outcomeIgnore},
		{"payment_request.expiry", "EXPIRED", outcomeExpired},
		{"payment.expiry", "EXPIRED", outcomeExpired},
		{"payment.failure", "FAILED", outcomeFailed},
		{"payment.succeeded", "SUCCEEDED", outcomeIgnore}, // bukan event v3 resmi
		{"refund.succeeded", "SUCCEEDED", outcomeIgnore},
	}
	for _, c := range cases {
		var n Notification
		n.Event, n.Data.Status = c.event, c.status
		if got, _ := classify(n); got != c.want {
			t.Errorf("%s/%s: dapat %v, ingin %v", c.event, c.status, got, c.want)
		}
	}
}

func TestCreatePaymentExpiryFollowsHold(t *testing.T) {
	repo := &memRepo{}
	var got ChargeRequest
	gw := gatewayFunc(func(_ context.Context, r ChargeRequest) (ChargeResult, error) {
		got = r
		return ChargeResult{GatewayRef: "x", Instruction: domain.PaymentInstruction{ExpiresAt: r.OrderTime.Add(time.Duration(r.ExpiryMinutes) * time.Minute)}}, nil
	})
	svc := NewService(gw, repo, &memSettler{}, testToken, "https://ztix.example/", nil)
	now := time.Date(2026, 12, 7, 10, 0, 0, 0, time.UTC)
	svc.now = func() time.Time { return now }
	o := domain.Order{ID: "o1", Code: "ZTX-1", Total: 100_000, HoldExpiresAt: now.Add(12*time.Minute + 30*time.Second)}
	if _, err := svc.CreatePayment(context.Background(), o, domain.MethodBCAVA); err != nil {
		t.Fatal(err)
	}
	// Dibulatkan ke bawah: kode bayar tidak boleh hidup lebih lama dari hold (AS-05).
	if got.ExpiryMinutes != 12 {
		t.Fatalf("expiryMinutes = %d, harus 12", got.ExpiryMinutes)
	}
	if got.ReturnURL != "https://ztix.example/orders/o1" {
		t.Fatalf("ReturnURL = %q", got.ReturnURL)
	}
}

// Checkout kedua yang datang saat checkout pertama masih memanggil gateway
// tidak boleh membuat charge kedua.
func TestCreatePaymentInProgressDoesNotChargeTwice(t *testing.T) {
	repo := &memRepo{}
	o := domain.Order{ID: "o1", Code: "ZTX-1", Total: 20_000, HoldExpiresAt: time.Now().Add(10 * time.Minute)}
	calls := 0
	var s *Service
	gw := gatewayFunc(func(ctx context.Context, r ChargeRequest) (ChargeResult, error) {
		calls++
		// Checkout paralel saat charge pertama belum selesai.
		if _, err := s.CreatePayment(ctx, o, r.Method); !errors.Is(err, domain.ErrPaymentInProgress) {
			t.Errorf("checkout paralel harus ErrPaymentInProgress, dapat %v", err)
		}
		return ChargeResult{GatewayRef: "ref", Instruction: domain.PaymentInstruction{Method: r.Method, Amount: r.Amount}}, nil
	})
	s = NewService(gw, repo, nil, testToken, "", nil)
	p, err := s.CreatePayment(context.Background(), o, domain.MethodQRIS)
	if err != nil || !p.Ready || calls != 1 {
		t.Fatalf("p=%+v err=%v charge=%d", p, err, calls)
	}
	again, err := s.CreatePayment(context.Background(), o, domain.MethodQRIS)
	if err != nil || again.ID != p.ID || calls != 1 {
		t.Fatalf("setelah siap harus memakai pembayaran yang sama, err=%v charge=%d", err, calls)
	}
}

// Charge yang gagal melepas reservasi, sehingga pembeli bisa mencoba lagi.
func TestCreatePaymentFailureReleasesReservation(t *testing.T) {
	repo := &memRepo{}
	fail := true
	gw := gatewayFunc(func(_ context.Context, r ChargeRequest) (ChargeResult, error) {
		if fail {
			return ChargeResult{}, errors.New("timeout")
		}
		return ChargeResult{GatewayRef: "ref", Instruction: domain.PaymentInstruction{Method: r.Method}}, nil
	})
	s := NewService(gw, repo, nil, testToken, "", nil)
	o := domain.Order{ID: "o1", Code: "ZTX-1", Total: 20_000, HoldExpiresAt: time.Now().Add(10 * time.Minute)}
	if _, err := s.CreatePayment(context.Background(), o, domain.MethodQRIS); !errors.Is(err, domain.ErrGatewayUnavailable) {
		t.Fatalf("harus ErrGatewayUnavailable, dapat %v", err)
	}
	if repo.pending != nil {
		t.Fatal("reservasi harus dilepas setelah charge gagal")
	}
	fail = false
	if p, err := s.CreatePayment(context.Background(), o, domain.MethodBCAVA); err != nil || !p.Ready {
		t.Fatalf("percobaan ulang (boleh metode lain) harus berhasil, err=%v", err)
	}
}

// Reservasi yang tertinggal (proses berhenti di tengah) diambil alih setelah basi.
func TestCreatePaymentTakesOverStaleReservation(t *testing.T) {
	repo := &memRepo{pending: &domain.Payment{ID: "old", OrderID: "o1", Method: domain.MethodQRIS}}
	gw := gatewayFunc(func(_ context.Context, r ChargeRequest) (ChargeResult, error) {
		return ChargeResult{GatewayRef: "ref", Instruction: domain.PaymentInstruction{Method: r.Method}}, nil
	})
	s := NewService(gw, repo, nil, testToken, "", nil)
	o := domain.Order{ID: "o1", Code: "ZTX-1", Total: 20_000, HoldExpiresAt: time.Now().Add(10 * time.Minute)}
	if _, err := s.CreatePayment(context.Background(), o, domain.MethodQRIS); !errors.Is(err, domain.ErrPaymentInProgress) {
		t.Fatalf("reservasi yang belum basi harus ditunggu, dapat %v", err)
	}
	repo.staleOK = true
	p, err := s.CreatePayment(context.Background(), o, domain.MethodQRIS)
	if err != nil || p.ID == "old" || !p.Ready {
		t.Fatalf("reservasi basi harus diganti, p=%+v err=%v", p, err)
	}
}

func TestCreatePaymentIsIdempotent(t *testing.T) {
	repo := &memRepo{}
	calls := 0
	gw := gatewayFunc(func(_ context.Context, r ChargeRequest) (ChargeResult, error) {
		calls++
		return ChargeResult{GatewayRef: "ref", Instruction: domain.PaymentInstruction{Method: r.Method, Amount: r.Amount}}, nil
	})
	s := NewService(gw, repo, nil, testToken, "", nil)
	o := domain.Order{ID: "o1", Code: "ZTX-1", Total: 10000, HoldExpiresAt: time.Now().Add(10 * time.Minute)}
	p1, err := s.CreatePayment(context.Background(), o, domain.MethodQRIS)
	if err != nil {
		t.Fatal(err)
	}
	p2, err := s.CreatePayment(context.Background(), o, domain.MethodQRIS)
	if err != nil {
		t.Fatal(err)
	}
	if calls != 1 || p1.ID != p2.ID {
		t.Fatalf("checkout ulang harus memakai pembayaran yang sama, charge=%d", calls)
	}
	if _, err := s.CreatePayment(context.Background(), o, domain.MethodBCAVA); !errors.Is(err, domain.ErrInvalidState) {
		t.Fatalf("ganti metode harus ditolak, dapat %v", err)
	}
}

func TestCreatePaymentHidesGatewayError(t *testing.T) {
	gw := gatewayFunc(func(context.Context, ChargeRequest) (ChargeResult, error) {
		return ChargeResult{}, errors.New("HTTP 400 API_VALIDATION_ERROR detail internal")
	})
	s := NewService(gw, &memRepo{}, nil, testToken, "", nil)
	o := domain.Order{ID: "o1", Code: "ZTX-1", Total: 50_000, HoldExpiresAt: time.Now().Add(10 * time.Minute)}
	_, err := s.CreatePayment(context.Background(), o, domain.MethodBRIVA)
	if !errors.Is(err, domain.ErrGatewayUnavailable) {
		t.Fatalf("error gateway harus dibungkus ErrGatewayUnavailable, dapat %v", err)
	}
}

func TestCreatePaymentChecksAmountLimit(t *testing.T) {
	called := false
	gw := gatewayFunc(func(context.Context, ChargeRequest) (ChargeResult, error) {
		called = true
		return ChargeResult{}, nil
	})
	s := NewService(gw, &memRepo{}, nil, testToken, "", nil)
	o := domain.Order{ID: "o1", Code: "ZTX-1", Total: 5_000, HoldExpiresAt: time.Now().Add(10 * time.Minute)}
	if _, err := s.CreatePayment(context.Background(), o, domain.MethodBCAVA); !errors.Is(err, domain.ErrInvalidInput) {
		t.Fatalf("BCA VA di bawah Rp10.000 harus ditolak, dapat %v", err)
	}
	if called {
		t.Fatal("gateway tidak boleh dipanggil bila nominal di luar batas")
	}
}
