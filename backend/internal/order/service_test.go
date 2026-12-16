package order

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"testing"
	"time"

	"ztix/internal/domain"
	"ztix/internal/inventory"
)

// ---------- Fake in-memory ----------

type fakeTx struct{}

// inTxKey menandai context di dalam transaksi, agar test bisa memastikan
// tidak ada panggilan ke sistem eksternal (cache) dari dalam WithinTx.
type inTxKey struct{}

func (fakeTx) WithinTx(ctx context.Context, fn func(context.Context) error) error {
	return fn(context.WithValue(ctx, inTxKey{}, true))
}

type fakeChanges struct {
	zones []string
	inTx  bool
}

func (f *fakeChanges) ZoneChanged(ctx context.Context, eventID, zoneID string) {
	if ctx.Value(inTxKey{}) != nil {
		f.inTx = true
	}
	f.zones = append(f.zones, eventID+"/"+zoneID)
}

type idemEntry struct{ orderID, hash string }

type fakeOrders struct {
	m    map[string]domain.Order
	keys map[string]idemEntry // buyerID|key
}

func (f *fakeOrders) ClaimIdempotencyKey(_ context.Context, buyerID, key, hash, orderID string) (bool, error) {
	if f.keys == nil {
		f.keys = map[string]idemEntry{}
	}
	k := buyerID + "|" + key
	if _, ok := f.keys[k]; ok {
		return false, nil
	}
	f.keys[k] = idemEntry{orderID, hash}
	return true, nil
}
func (f *fakeOrders) FindIdempotencyKey(_ context.Context, buyerID, key string) (string, string, error) {
	e, ok := f.keys[buyerID+"|"+key]
	if !ok {
		return "", "", domain.ErrNotFound
	}
	return e.orderID, e.hash, nil
}

func (f *fakeOrders) Insert(_ context.Context, o domain.Order) error { f.m[o.ID] = o; return nil }
func (f *fakeOrders) Get(_ context.Context, id string) (domain.Order, error) {
	o, ok := f.m[id]
	if !ok {
		return o, domain.ErrNotFound
	}
	return o, nil
}
func (f *fakeOrders) GetForUpdate(ctx context.Context, id string) (domain.Order, error) {
	return f.Get(ctx, id)
}
func (f *fakeOrders) UpdateStatus(_ context.Context, id string, to domain.OrderStatus) error {
	o := f.m[id]
	o.Status = to
	f.m[id] = o
	return nil
}
func (f *fakeOrders) SetBuyerContact(context.Context, string, Contact) error { return nil }
func (f *fakeOrders) FindExpired(_ context.Context, now time.Time, _ int) ([]string, error) {
	var ids []string
	for id, o := range f.m {
		if o.Status == domain.OrderAwaitingPayment && !now.Before(o.HoldExpiresAt) {
			ids = append(ids, id)
		}
	}
	return ids, nil
}

type fakeCatalog struct {
	ev    domain.Event
	zones map[string]domain.Zone
	seats map[string]domain.Seat
}

func (c *fakeCatalog) GetEvent(context.Context, string) (domain.Event, error) { return c.ev, nil }
func (c *fakeCatalog) GetZone(_ context.Context, id string) (domain.Zone, error) {
	z, ok := c.zones[id]
	if !ok {
		return z, domain.ErrNotFound
	}
	return z, nil
}
func (c *fakeCatalog) GetSeats(_ context.Context, zoneID string, ids []string) ([]domain.Seat, error) {
	var out []domain.Seat
	for _, id := range ids {
		if s, ok := c.seats[id]; ok && s.ZoneID == zoneID {
			out = append(out, s)
		}
	}
	return out, nil
}
func (c *fakeCatalog) LockLayout(context.Context, string) error { return nil }

// fakeSeatStore meniru perilaku SQL di SeatRepository (termasuk lazy expiry).
type fakeSeatStore struct {
	seats map[string]*domain.Seat
	now   func() time.Time
}

func (s *fakeSeatStore) avail(st *domain.Seat) bool {
	return st.EffectiveStatus(s.now()) == domain.SeatAvailable
}
func (s *fakeSeatStore) HoldIfAvailable(_ context.Context, _ string, ids []string, orderID string, until time.Time) (int, error) {
	n := 0
	for _, id := range ids {
		if st, ok := s.seats[id]; ok && s.avail(st) {
			n++
		}
	}
	if n != len(ids) { // meniru rollback: tidak ada yang berubah
		return n, nil
	}
	for _, id := range ids {
		st := s.seats[id]
		st.Status, st.HeldByOrder, st.HeldUntil = domain.SeatHeld, orderID, &until
	}
	return n, nil
}
func (s *fakeSeatStore) UnavailableAmong(_ context.Context, _ string, ids []string) ([]string, error) {
	var out []string
	for _, id := range ids {
		if st, ok := s.seats[id]; !ok || !s.avail(st) {
			out = append(out, id)
		}
	}
	return out, nil
}
func (s *fakeSeatStore) CountHeldBy(_ context.Context, orderID string) (int, error) {
	n := 0
	for _, st := range s.seats {
		if st.Status == domain.SeatHeld && st.HeldByOrder == orderID {
			n++
		}
	}
	return n, nil
}
func (s *fakeSeatStore) ConfirmHeld(_ context.Context, orderID string) (int, error) {
	n := 0
	for _, st := range s.seats {
		if st.Status == domain.SeatHeld && st.HeldByOrder == orderID {
			st.Status, st.HeldUntil = domain.SeatSold, nil
			n++
		}
	}
	return n, nil
}
func (s *fakeSeatStore) ReleaseHeld(_ context.Context, orderID string) (int, error) {
	n := 0
	for _, st := range s.seats {
		if st.Status == domain.SeatHeld && st.HeldByOrder == orderID {
			st.Status, st.HeldByOrder, st.HeldUntil = domain.SeatAvailable, "", nil
			n++
		}
	}
	return n, nil
}

type fakeQuota struct{ z *domain.Zone }

func (q *fakeQuota) ReserveQuota(_ context.Context, _ string, n int) (bool, error) {
	if q.z.RemainingQuota() < n {
		return false, nil
	}
	q.z.HeldCount += n
	return true, nil
}
func (q *fakeQuota) CommitQuota(_ context.Context, _ string, n int) error {
	q.z.HeldCount -= n
	q.z.SoldCount += n
	return nil
}
func (q *fakeQuota) ReleaseQuota(_ context.Context, _ string, n int) error {
	q.z.HeldCount -= n
	return nil
}

type fakeTickets struct{ issued int }

func (f *fakeTickets) IssueTickets(_ context.Context, o domain.Order) ([]domain.Ticket, error) {
	f.issued += len(o.Items)
	return make([]domain.Ticket, len(o.Items)), nil
}

type fakeNotifier struct{ sent int }

func (f *fakeNotifier) SendTickets(context.Context, domain.Order, []domain.Ticket) error {
	f.sent++
	return nil
}

// ---------- Fixture ----------

type fixture struct {
	svc     *Service
	orders  *fakeOrders
	seats   *fakeSeatStore
	quota   *domain.Zone
	tickets *fakeTickets
	notif   *fakeNotifier
	changes *fakeChanges
	clock   *time.Time
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	now := time.Date(2026, 12, 7, 10, 0, 0, 0, time.UTC)
	clock := &now
	nowFn := func() time.Time { return *clock }
	ev := domain.Event{ID: "ev1", Status: domain.EventPublished, SalesStart: now.Add(-time.Hour),
		SalesEnd: now.Add(24 * time.Hour), MaxTicketsPerOrder: 4, HoldMinutes: 15}
	seated := domain.Zone{ID: "zA", EventID: "ev1", Type: domain.ZoneSeated, PriceRegular: 100, PriceVIP: 300}
	standing := &domain.Zone{ID: "zF", EventID: "ev1", Type: domain.ZoneStanding, Capacity: 3, Price: 50}
	seats := map[string]domain.Seat{}
	store := &fakeSeatStore{seats: map[string]*domain.Seat{}, now: nowFn}
	for _, id := range []string{"A1", "A2", "A3", "A4", "A5"} {
		s := domain.Seat{ID: id, ZoneID: "zA", Class: domain.SeatRegular, Status: domain.SeatAvailable}
		if id == "A1" {
			s.Class = domain.SeatVIP
		}
		seats[id] = s
		cp := s
		store.seats[id] = &cp
	}
	orders := &fakeOrders{m: map[string]domain.Order{}}
	tk, nt, ch := &fakeTickets{}, &fakeNotifier{}, &fakeChanges{}
	svc := NewService(Deps{
		Tx: fakeTx{}, Orders: orders,
		Catalog: &fakeCatalog{ev: ev, zones: map[string]domain.Zone{"zA": seated, "zF": *standing}, seats: seats},
		Inventories: map[domain.ZoneType]inventory.Service{
			domain.ZoneSeated:   inventory.NewSeatInventory(store),
			domain.ZoneStanding: inventory.NewQuotaInventory(&fakeQuota{z: standing}),
		},
		Tickets: tk, Notifier: nt, ZoneChanges: ch, FeePerTicket: 10, Now: nowFn,
		Log: slog.New(slog.NewTextHandler(io.Discard, nil)),
	})
	return &fixture{svc: svc, orders: orders, seats: store, quota: standing, tickets: tk, notif: nt, changes: ch, clock: clock}
}

// ---------- Test ----------

func TestCreateOrder_SeatedPricesAndHold(t *testing.T) {
	f := newFixture(t)
	o, err := f.svc.CreateOrder(context.Background(), "buyer1", "zA", domain.Selection{SeatIDs: []string{"A1", "A2"}})
	if err != nil {
		t.Fatal(err)
	}
	if o.Subtotal != 400 || o.ServiceFee != 20 || o.Total != 420 {
		t.Fatalf("harga salah: %+v", o)
	}
	if !o.HoldExpiresAt.Equal(f.clock.Add(15 * time.Minute)) {
		t.Fatalf("durasi hold harus 15 menit, dapat %v", o.HoldExpiresAt.Sub(*f.clock))
	}
	if f.seats.seats["A1"].Status != domain.SeatHeld {
		t.Fatal("A1 harus HELD")
	}
}

const idemKey = "0f3c2a9e-7b1d-4c55-9a0e-2d6f1b8c4e71"

// Klik ganda atau retry dengan Idempotency-Key yang sama tidak boleh menahan
// kuota dua kali, dan harus mengembalikan order yang sama.
func TestCreateOrderIdempotent_ReplayDoesNotHoldTwice(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	sel := domain.Selection{Quantity: 2}
	o1, replayed, err := f.svc.CreateOrderIdempotent(ctx, "b", idemKey, "zF", sel)
	if err != nil || replayed {
		t.Fatalf("request pertama: replayed=%v err=%v", replayed, err)
	}
	o2, replayed, err := f.svc.CreateOrderIdempotent(ctx, "b", idemKey, "zF", sel)
	if err != nil || !replayed || o2.ID != o1.ID {
		t.Fatalf("request ulang harus mengembalikan order yang sama: replayed=%v err=%v", replayed, err)
	}
	if f.quota.HeldCount != 2 || len(f.orders.m) != 1 {
		t.Fatalf("kuota ditahan %d (harus 2), order %d (harus 1)", f.quota.HeldCount, len(f.orders.m))
	}

	// Urutan kursi berbeda tetap dianggap pesanan yang sama.
	k2 := "seat-key-0000000000000001"
	a, _, err := f.svc.CreateOrderIdempotent(ctx, "b", k2, "zA", domain.Selection{SeatIDs: []string{"A2", "A3"}})
	if err != nil {
		t.Fatal(err)
	}
	b, replayed, err := f.svc.CreateOrderIdempotent(ctx, "b", k2, "zA", domain.Selection{SeatIDs: []string{"A3", "A2"}})
	if err != nil || !replayed || a.ID != b.ID {
		t.Fatalf("pesanan kursi ulang harus replay, bukan SEAT_UNAVAILABLE: replayed=%v err=%v", replayed, err)
	}
}

func TestCreateOrderIdempotent_KeyRules(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	if _, _, err := f.svc.CreateOrderIdempotent(ctx, "b", idemKey, "zF", domain.Selection{Quantity: 1}); err != nil {
		t.Fatal(err)
	}
	// Kunci sama, isi berbeda: ditolak dan tidak ada hold baru.
	if _, _, err := f.svc.CreateOrderIdempotent(ctx, "b", idemKey, "zF", domain.Selection{Quantity: 2}); !errors.Is(err, domain.ErrIdempotencyKeyReused) {
		t.Fatalf("harus ErrIdempotencyKeyReused, dapat %v", err)
	}
	if f.quota.HeldCount != 1 {
		t.Fatalf("kuota tidak boleh bertambah, ditahan %d", f.quota.HeldCount)
	}
	// Kunci milik pembeli lain tidak saling memengaruhi.
	if _, replayed, err := f.svc.CreateOrderIdempotent(ctx, "c", idemKey, "zF", domain.Selection{Quantity: 1}); err != nil || replayed {
		t.Fatalf("pembeli lain dengan kunci sama harus order baru: replayed=%v err=%v", replayed, err)
	}
	for _, bad := range []string{"pendek", "ada spasi di dalam kunci ini", "x<script>-0000000000"} {
		if _, _, err := f.svc.CreateOrderIdempotent(ctx, "b", bad, "zF", domain.Selection{Quantity: 1}); !errors.Is(err, domain.ErrInvalidInput) {
			t.Fatalf("kunci %q harus ditolak, dapat %v", bad, err)
		}
	}
}

func TestCancelIsIdempotent(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	o, err := f.svc.CreateOrder(ctx, "b", "zA", domain.Selection{SeatIDs: []string{"A4"}})
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		if err := f.svc.Cancel(ctx, "b", o.ID); err != nil {
			t.Fatalf("pembatalan ke-%d: %v", i+1, err)
		}
	}
	if f.orders.m[o.ID].Status != domain.OrderCancelled || f.seats.seats["A4"].Status != domain.SeatAvailable {
		t.Fatal("order harus CANCELLED dan kursi tersedia")
	}
	if err := f.svc.Cancel(ctx, "lain", o.ID); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("order orang lain harus NotFound, dapat %v", err)
	}
}

// AC-01: dua pembeli memilih kursi yang sama, hanya satu yang berhasil.
func TestCreateOrder_SameSeatOnlyOneWins(t *testing.T) {
	f := newFixture(t)
	if _, err := f.svc.CreateOrder(context.Background(), "x", "zA", domain.Selection{SeatIDs: []string{"A5"}}); err != nil {
		t.Fatal(err)
	}
	_, err := f.svc.CreateOrder(context.Background(), "y", "zA", domain.Selection{SeatIDs: []string{"A4", "A5"}})
	var se *domain.SeatUnavailableError
	if !errors.As(err, &se) || len(se.Seats) != 1 || se.Seats[0] != "A5" {
		t.Fatalf("harus gagal di A5, dapat %v", err)
	}
	// Semua atau tidak sama sekali: A4 tidak boleh ikut tertahan.
	if f.seats.seats["A4"].Status != domain.SeatAvailable {
		t.Fatal("A4 tidak boleh tertahan saat hold gagal")
	}
}

// AC-05: melebihi batas tiket per order.
func TestCreateOrder_LimitExceeded(t *testing.T) {
	f := newFixture(t)
	_, err := f.svc.CreateOrder(context.Background(), "b", "zA", domain.Selection{SeatIDs: []string{"A1", "A2", "A3", "A4", "A5"}})
	if !errors.Is(err, domain.ErrLimitExceeded) {
		t.Fatalf("harus ErrLimitExceeded, dapat %v", err)
	}
	for id, s := range f.seats.seats {
		if s.Status != domain.SeatAvailable {
			t.Fatalf("%s tidak boleh tertahan", id)
		}
	}
}

func TestCreateOrder_SelectionMustMatchZoneType(t *testing.T) {
	f := newFixture(t)
	if _, err := f.svc.CreateOrder(context.Background(), "b", "zF", domain.Selection{SeatIDs: []string{"A1"}}); !errors.Is(err, domain.ErrSelectionMismatch) {
		t.Fatalf("zona berdiri tidak boleh menerima kursi, dapat %v", err)
	}
}

func TestCreateOrder_StandingQuota(t *testing.T) {
	f := newFixture(t)
	if _, err := f.svc.CreateOrder(context.Background(), "b", "zF", domain.Selection{Quantity: 2}); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.CreateOrder(context.Background(), "c", "zF", domain.Selection{Quantity: 2}); !errors.Is(err, domain.ErrQuotaInsufficient) {
		t.Fatalf("kuota tersisa 1, harus ditolak, dapat %v", err)
	}
}

// AC-03: pembayaran lunas -> PAID, tiket terbit, notifikasi terkirim. Notifikasi ganda tidak diproses dua kali.
func TestMarkPaid_IdempotentAndIssuesTickets(t *testing.T) {
	f := newFixture(t)
	o, _ := f.svc.CreateOrder(context.Background(), "b", "zF", domain.Selection{Quantity: 2})
	for i := 0; i < 2; i++ {
		if err := f.svc.MarkPaid(context.Background(), o.ID); err != nil {
			t.Fatal(err)
		}
	}
	if f.orders.m[o.ID].Status != domain.OrderPaid || f.tickets.issued != 2 || f.notif.sent != 1 {
		t.Fatalf("status=%s issued=%d sent=%d", f.orders.m[o.ID].Status, f.tickets.issued, f.notif.sent)
	}
	if f.quota.SoldCount != 2 || f.quota.HeldCount != 0 {
		t.Fatalf("kuota salah: %+v", f.quota)
	}
}

// AC-02: hold habis -> EXPIRED dan kursi kembali tersedia.
func TestExpireDue_ReleasesSeats(t *testing.T) {
	f := newFixture(t)
	o, _ := f.svc.CreateOrder(context.Background(), "b", "zA", domain.Selection{SeatIDs: []string{"A2", "A3"}})
	*f.clock = f.clock.Add(15 * time.Minute)
	n, err := f.svc.ExpireDue(context.Background(), 100)
	if err != nil || n != 1 {
		t.Fatalf("n=%d err=%v", n, err)
	}
	if f.orders.m[o.ID].Status != domain.OrderExpired || f.seats.seats["A2"].Status != domain.SeatAvailable {
		t.Fatal("order harus EXPIRED dan kursi tersedia")
	}
}

// E6 / temuan T1: pembayaran telat, kursi sudah dibeli orang lain -> NEEDS_REFUND.
func TestMarkPaid_LatePaymentSeatTaken(t *testing.T) {
	f := newFixture(t)
	o, _ := f.svc.CreateOrder(context.Background(), "x", "zA", domain.Selection{SeatIDs: []string{"A3"}})
	*f.clock = f.clock.Add(16 * time.Minute) // hold lewat, job belum jalan
	// Lazy expiry: pembeli lain boleh mengambil A3.
	if _, err := f.svc.CreateOrder(context.Background(), "y", "zA", domain.Selection{SeatIDs: []string{"A3"}}); err != nil {
		t.Fatalf("A3 harus bisa diambil setelah hold lewat: %v", err)
	}
	if err := f.svc.MarkPaid(context.Background(), o.ID); err != nil {
		t.Fatal(err)
	}
	if got := f.orders.m[o.ID].Status; got != domain.OrderNeedsRefund {
		t.Fatalf("harus NEEDS_REFUND, dapat %s", got)
	}
	if f.seats.seats["A3"].HeldByOrder == o.ID {
		t.Fatal("kursi tidak boleh kembali ke order yang telat")
	}
}

// T1: setelah admin mengembalikan dana (REFUNDED), notifikasi lunas yang
// dikirim ulang tidak boleh menahan ulang kursi atau menerbitkan tiket.
func TestMarkPaid_IgnoresRefundedOrder(t *testing.T) {
	f := newFixture(t)
	o, _ := f.svc.CreateOrder(context.Background(), "x", "zA", domain.Selection{SeatIDs: []string{"A4"}})
	*f.clock = f.clock.Add(16 * time.Minute)
	if _, err := f.svc.ExpireDue(context.Background(), 10); err != nil {
		t.Fatal(err)
	}
	stored := f.orders.m[o.ID]
	stored.Status = domain.OrderRefunded
	f.orders.m[o.ID] = stored
	changesBefore := len(f.changes.zones)
	if err := f.svc.MarkPaid(context.Background(), o.ID); err != nil {
		t.Fatal(err)
	}
	if f.orders.m[o.ID].Status != domain.OrderRefunded || f.seats.seats["A4"].Status != domain.SeatAvailable {
		t.Fatalf("order REFUNDED tidak boleh berubah: status=%s seat=%s", f.orders.m[o.ID].Status, f.seats.seats["A4"].Status)
	}
	if f.notif.sent != 0 || len(f.changes.zones) != changesBefore {
		t.Fatalf("tidak boleh ada tiket atau invalidasi cache: sent=%d changes=%v", f.notif.sent, f.changes.zones)
	}
}

// E6: pembayaran telat tapi kursi masih kosong -> ditahan ulang lalu PAID.
func TestMarkPaid_LatePaymentSeatStillFree(t *testing.T) {
	f := newFixture(t)
	o, _ := f.svc.CreateOrder(context.Background(), "x", "zA", domain.Selection{SeatIDs: []string{"A4"}})
	*f.clock = f.clock.Add(16 * time.Minute)
	if _, err := f.svc.ExpireDue(context.Background(), 10); err != nil {
		t.Fatal(err)
	}
	if err := f.svc.MarkPaid(context.Background(), o.ID); err != nil {
		t.Fatal(err)
	}
	if f.orders.m[o.ID].Status != domain.OrderPaid || f.seats.seats["A4"].Status != domain.SeatSold {
		t.Fatalf("status=%s seat=%s", f.orders.m[o.ID].Status, f.seats.seats["A4"].Status)
	}
}

// Cache peta kursi dan sisa kuota dihapus setelah setiap perubahan yang
// commit, tidak dari dalam transaksi, dan tidak untuk operasi yang gagal atau
// tidak mengubah apa pun.
func TestZoneChangedAfterCommitOnly(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	o, err := f.svc.CreateOrder(ctx, "b", "zA", domain.Selection{SeatIDs: []string{"A2"}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.CreateOrder(ctx, "c", "zA", domain.Selection{SeatIDs: []string{"A2"}}); err == nil {
		t.Fatal("kursi yang sama harus ditolak")
	}
	if len(f.changes.zones) != 1 || f.changes.zones[0] != "ev1/zA" {
		t.Fatalf("hold sukses saja yang memberi tahu: %v", f.changes.zones)
	}
	for range 2 {
		if err := f.svc.Cancel(ctx, "b", o.ID); err != nil {
			t.Fatal(err)
		}
	}
	if len(f.changes.zones) != 2 {
		t.Fatalf("pembatalan ulang tidak boleh memberi tahu lagi: %v", f.changes.zones)
	}

	p, err := f.svc.CreateOrder(ctx, "b", "zF", domain.Selection{Quantity: 2})
	if err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if err := f.svc.MarkPaid(ctx, p.ID); err != nil {
			t.Fatal(err)
		}
	}
	if err := f.svc.MarkFailed(ctx, p.ID, domain.OrderExpired); err != nil {
		t.Fatal(err)
	}
	if len(f.changes.zones) != 4 || f.changes.zones[3] != "ev1/zF" {
		t.Fatalf("hold dan lunas masing-masing sekali, notifikasi ulang dan order final diabaikan: %v", f.changes.zones)
	}
	if f.changes.inTx {
		t.Fatal("ZoneChanged tidak boleh dipanggil dari dalam WithinTx")
	}
}

func TestContactValidation(t *testing.T) {
	ok := Contact{Name: "Budi", Email: "budi@example.com", Phone: "+6281234567890"}
	if err := ok.Validate(); err != nil {
		t.Fatal(err)
	}
	bad := []Contact{{Name: "", Email: "a@b.co", Phone: "08123456789"}, {Name: "A", Email: "bukan-email", Phone: "08123456789"}, {Name: "A", Email: "a@b.co", Phone: "12ab"}}
	for _, c := range bad {
		if err := c.Validate(); !errors.Is(err, domain.ErrInvalidInput) {
			t.Fatalf("%+v harus ditolak", c)
		}
	}
}
