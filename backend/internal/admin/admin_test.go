package admin

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"ztix/internal/domain"
)

type stubRepo struct {
	Repository
	status  map[string]domain.OrderStatus
	refs    map[string]string
	audits  []string
	inTx    bool
	lockedT bool // GetOrderStatusForUpdate dipanggil di dalam transaksi
}

func (*stubRepo) ListOrdersByStatus(context.Context, domain.OrderStatus) ([]RefundOrder, error) {
	return []RefundOrder{{Code: "ZTX-1"}}, nil
}
func (*stubRepo) ListEventsByStatus(context.Context, domain.EventStatus) ([]EventSummary, error) {
	return nil, nil
}
func (r *stubRepo) GetOrderStatusForUpdate(_ context.Context, id string) (domain.OrderStatus, error) {
	r.lockedT = r.inTx
	st, ok := r.status[id]
	if !ok {
		return "", domain.ErrNotFound
	}
	return st, nil
}
func (r *stubRepo) MarkOrderRefunded(_ context.Context, id, ref string, _ time.Time) (bool, error) {
	if r.status[id] != domain.OrderNeedsRefund {
		return false, nil
	}
	r.status[id], r.refs[id] = domain.OrderRefunded, ref
	return true, nil
}
func (r *stubRepo) Audit(_ context.Context, _, action, target string, _ map[string]any) error {
	r.audits = append(r.audits, action+":"+target)
	return nil
}

type stubTx struct{ r *stubRepo }

func (t stubTx) WithinTx(ctx context.Context, fn func(context.Context) error) error {
	t.r.inTx = true
	defer func() { t.r.inTx = false }()
	return fn(ctx)
}

func newStub() (*Service, *stubRepo) {
	r := &stubRepo{status: map[string]domain.OrderStatus{}, refs: map[string]string{}}
	return NewService(r, stubTx{r}), r
}

func TestOrdersOnlyNeedsRefund(t *testing.T) {
	s, _ := newStub()
	if _, err := s.Orders(context.Background(), domain.OrderPaid); !errors.Is(err, domain.ErrInvalidInput) {
		t.Fatalf("status selain NEEDS_REFUND dan REFUNDED harus ditolak, dapat %v", err)
	}
	for _, st := range []domain.OrderStatus{domain.OrderNeedsRefund, domain.OrderRefunded} {
		if out, err := s.Orders(context.Background(), st); err != nil || len(out) != 1 {
			t.Fatalf("%s harus dilayani, dapat %v %v", st, out, err)
		}
	}
}

// T1, W-03: admin menandai refund selesai dengan nomor referensi. Hanya order
// NEEDS_REFUND yang bisa diubah, status dikunci dulu, dan klik ganda tidak
// menimpa referensi pertama.
func TestMarkRefunded(t *testing.T) {
	s, r := newStub()
	ctx := context.Background()
	r.status["o1"], r.status["o2"] = domain.OrderNeedsRefund, domain.OrderPaid

	for _, bad := range []string{"", "  ab ", "rfd\n123", strings.Repeat("x", 101)} {
		if err := s.MarkRefunded(ctx, "admin", "o1", bad); !errors.Is(err, domain.ErrInvalidInput) {
			t.Fatalf("referensi %q harus ditolak, dapat %v", bad, err)
		}
	}
	if r.status["o1"] != domain.OrderNeedsRefund {
		t.Fatal("referensi tidak sah tidak boleh mengubah order")
	}
	if err := s.MarkRefunded(ctx, "admin", "o1", "  rfd-001  "); err != nil {
		t.Fatal(err)
	}
	if r.status["o1"] != domain.OrderRefunded || r.refs["o1"] != "rfd-001" || !r.lockedT {
		t.Fatalf("order harus REFUNDED dengan referensi rapi setelah dikunci: %s %q locked=%v", r.status["o1"], r.refs["o1"], r.lockedT)
	}
	if err := s.MarkRefunded(ctx, "admin", "o1", "rfd-002"); err != nil || r.refs["o1"] != "rfd-001" {
		t.Fatalf("penandaan ulang harus idempoten tanpa menimpa referensi: %v %q", err, r.refs["o1"])
	}
	if len(r.audits) != 1 || r.audits[0] != "order.refunded:o1" {
		t.Fatalf("tepat satu audit log harus tercatat, dapat %v", r.audits)
	}
	if err := s.MarkRefunded(ctx, "admin", "o2", "rfd-003"); !errors.Is(err, domain.ErrInvalidState) {
		t.Fatalf("order PAID tidak boleh ditandai direfund, dapat %v", err)
	}
	if err := s.MarkRefunded(ctx, "admin", "tidak-ada", "rfd-004"); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("order yang tidak ada harus NotFound, dapat %v", err)
	}
}

func TestEventsRejectsUnknownStatus(t *testing.T) {
	s, _ := newStub()
	if _, err := s.Events(context.Background(), "HACKED"); !errors.Is(err, domain.ErrInvalidInput) {
		t.Fatalf("status tidak dikenal harus ditolak, dapat %v", err)
	}
	if _, err := s.Events(context.Background(), domain.EventPendingReview); err != nil {
		t.Fatal(err)
	}
}
