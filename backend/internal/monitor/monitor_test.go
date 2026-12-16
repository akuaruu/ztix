package monitor

import (
	"context"
	"errors"
	"testing"

	"ztix/internal/domain"
)

type fakeRepo struct {
	owners   map[string]string // eventID -> organizerID
	counts   map[domain.OrderStatus]int
	filters  []OrderFilter
	scopes   []OrderScope
	exported []string
	limit    int
	audits   []string
	auditErr error
}

func (f *fakeRepo) Audit(_ context.Context, actorID, action, target string, _ map[string]any) error {
	if f.auditErr != nil {
		return f.auditErr
	}
	f.audits = append(f.audits, actorID+" "+action+" "+target)
	return nil
}

func (f *fakeRepo) EventOrganizer(_ context.Context, eventID string) (string, error) {
	o, ok := f.owners[eventID]
	if !ok {
		return "", domain.ErrNotFound
	}
	return o, nil
}

func (f *fakeRepo) ListOrders(_ context.Context, flt OrderFilter) ([]OrderSummary, error) {
	f.filters = append(f.filters, flt)
	return []OrderSummary{{ID: "o"}}, nil
}

func (f *fakeRepo) CountByStatus(_ context.Context, s OrderScope) (map[domain.OrderStatus]int, error) {
	f.scopes = append(f.scopes, s)
	return f.counts, nil
}

func (f *fakeRepo) PaidSummary(_ context.Context, s OrderScope) (PartnerSummary, error) {
	return PartnerSummary{Revenue: 300_000, TicketsSold: 2}, nil
}

func (f *fakeRepo) TicketCounts(context.Context, string) (int, int, error) { return 10, 4, nil }

func (f *fakeRepo) ListCheckInLogs(context.Context, string, int) ([]CheckInLog, error) {
	return nil, nil
}

func (f *fakeRepo) EachTicket(_ context.Context, eventID string, limit int, fn func(TicketExportRow) error) error {
	f.exported = append(f.exported, eventID)
	f.limit = limit
	for _, code := range []string{"ZTX-1", "ZTX-2"} {
		if err := fn(TicketExportRow{OrderCode: code}); err != nil {
			return err
		}
	}
	return nil
}

// FR-16: ekspor hanya untuk pemilik event, dibatasi MaxExportRows, dan event
// milik orang lain tidak pernah dibaca.
func TestExportTicketsOwnerOnly(t *testing.T) {
	svc, repo := newSvc()
	ctx := context.Background()
	var rows []string
	if err := svc.ExportTickets(ctx, "org-1", "ev-1", func(r TicketExportRow) error {
		rows = append(rows, r.OrderCode)
		return nil
	}); err != nil || len(rows) != 2 || repo.limit != MaxExportRows {
		t.Fatalf("ekspor pemilik: rows=%v limit=%d err=%v", rows, repo.limit, err)
	}
	if err := svc.ExportTickets(ctx, "org-1", "ev-2", func(TicketExportRow) error { return nil }); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("event milik penyelenggara lain harus NotFound, dapat %v", err)
	}
	if err := svc.ExportTickets(ctx, "", "ev-1", func(TicketExportRow) error { return nil }); !errors.Is(err, domain.ErrForbidden) {
		t.Fatalf("tanpa penyelenggara harus Forbidden, dapat %v", err)
	}
	if len(repo.exported) != 1 {
		t.Fatalf("data event lain tidak boleh dibaca: %v", repo.exported)
	}
}

// 05-standar-keamanan: setiap ekspor dicatat di audit log, hanya oleh pemilik
// event, dan ekspor ditolak bila audit gagal dicatat.
func TestBeginExportAudits(t *testing.T) {
	svc, repo := newSvc()
	ctx := context.Background()
	if err := svc.BeginExport(ctx, "org-1", "ev-1", ExportKindTickets); err != nil {
		t.Fatal(err)
	}
	if err := svc.BeginExport(ctx, "org-1", "ev-1", ExportKindSales); err != nil {
		t.Fatal(err)
	}
	if len(repo.audits) != 2 || repo.audits[0] != "org-1 export.tickets ev-1" || repo.audits[1] != "org-1 export.sales ev-1" {
		t.Fatalf("audit ekspor salah: %v", repo.audits)
	}
	if err := svc.BeginExport(ctx, "org-1", "ev-2", ExportKindTickets); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("event orang lain harus NotFound, dapat %v", err)
	}
	if err := svc.BeginExport(ctx, "org-1", "ev-1", "orders"); !errors.Is(err, domain.ErrInvalidInput) {
		t.Fatalf("jenis ekspor tak dikenal harus ditolak, dapat %v", err)
	}
	if len(repo.audits) != 2 {
		t.Fatalf("percobaan yang ditolak tidak boleh tercatat sebagai ekspor: %v", repo.audits)
	}
	repo.auditErr = errors.New("db mati")
	if err := svc.BeginExport(ctx, "org-1", "ev-1", ExportKindTickets); err == nil {
		t.Fatal("ekspor harus ditolak bila audit gagal dicatat")
	}
}

func newSvc() (*Service, *fakeRepo) {
	r := &fakeRepo{
		owners: map[string]string{"ev-1": "org-1", "ev-2": "org-2"},
		counts: map[domain.OrderStatus]int{domain.OrderAwaitingPayment: 3, domain.OrderPaid: 40, domain.OrderFailed: 5, domain.OrderCancelled: 2},
	}
	return NewService(r), r
}

// Pembeli hanya melihat order miliknya: query selalu dibatasi buyer ID, tidak
// pernah memakai filter penyelenggara, dan kata pencarian diabaikan.
func TestMyOrdersOnlyOwn(t *testing.T) {
	svc, repo := newSvc()
	if _, err := svc.MyOrders(context.Background(), "buyer-1", PageRequest{Query: "x"}); err != nil {
		t.Fatal(err)
	}
	f := repo.filters[0]
	if f.BuyerID != "buyer-1" || f.OrganizerID != "" || f.EventID != "" || f.Query != "" {
		t.Fatalf("filter salah: %+v", f)
	}
	if _, err := svc.MyOrders(context.Background(), "", PageRequest{}); !errors.Is(err, domain.ErrForbidden) {
		t.Fatalf("tanpa buyer ID harus ditolak, dapat %v", err)
	}
}

func TestOrderPagination(t *testing.T) {
	svc, repo := newSvc() // 50 order: 3 + 40 + 5 + 2
	ctx := context.Background()

	p, err := svc.MyOrders(ctx, "b", PageRequest{})
	if err != nil {
		t.Fatal(err)
	}
	if p.Page != 1 || p.PageSize != DefaultPageSize || p.Total != 50 || p.TotalPages != 3 {
		t.Fatalf("halaman bawaan salah: %+v", p)
	}
	if f := repo.filters[0]; f.Offset != 0 || f.Limit != DefaultPageSize {
		t.Fatalf("offset/limit salah: %+v", f)
	}

	p, _ = svc.MyOrders(ctx, "b", PageRequest{Page: 3, PageSize: 20})
	if f := repo.filters[1]; f.Offset != 40 || f.Limit != 20 || len(p.Orders) != 1 {
		t.Fatalf("halaman 3 harus offset 40: %+v", f)
	}

	// Saringan beberapa status: total dari jumlah status yang dipilih saja.
	p, _ = svc.MyOrders(ctx, "b", PageRequest{PageSize: 5, Statuses: []domain.OrderStatus{domain.OrderFailed, domain.OrderCancelled, domain.OrderFailed}})
	if p.Total != 7 || p.TotalPages != 2 || len(repo.filters[2].Statuses) != 2 {
		t.Fatalf("saringan gagal+dibatalkan salah: %+v %+v", p, repo.filters[2])
	}
	if p.Counts[domain.OrderPaid] != 40 {
		t.Fatal("counts harus tetap berisi semua status untuk chip filter")
	}

	// Halaman di luar jangkauan dijawab kosong tanpa query daftar.
	before := len(repo.filters)
	p, err = svc.MyOrders(ctx, "b", PageRequest{Page: 9})
	if err != nil || len(p.Orders) != 0 || p.Orders == nil || p.TotalPages != 3 || len(repo.filters) != before {
		t.Fatalf("halaman di luar jangkauan: %+v %v", p, err)
	}
}

func TestOrderPaginationRejectsBadInput(t *testing.T) {
	svc, _ := newSvc()
	ctx := context.Background()
	long := make([]rune, MaxQueryLength+1)
	for i := range long {
		long[i] = 'a'
	}
	for name, req := range map[string]PageRequest{
		"page negatif":       {Page: -1},
		"page terlalu besar": {Page: MaxPage + 1},
		"pageSize > maks":    {PageSize: MaxPageSize + 1},
		"status asing":       {Statuses: []domain.OrderStatus{"LUNAS"}},
		"query panjang":      {Query: string(long)},
	} {
		if _, _, err := svc.OrganizerOrders(ctx, "org-1", "", req); !errors.Is(err, domain.ErrInvalidInput) {
			t.Fatalf("%s: harus ErrInvalidInput, dapat %v", name, err)
		}
	}
}

func TestOrganizerOrdersOtherEventNotFound(t *testing.T) {
	svc, repo := newSvc()
	ctx := context.Background()
	for _, ev := range []string{"ev-2", "ev-tidak-ada"} {
		if _, _, err := svc.OrganizerOrders(ctx, "org-1", ev, PageRequest{}); !errors.Is(err, domain.ErrNotFound) {
			t.Fatalf("%s: harus ErrNotFound, dapat %v", ev, err)
		}
	}
	if len(repo.filters) != 0 || len(repo.scopes) != 0 {
		t.Fatal("order tidak boleh dibaca untuk event milik orang lain")
	}
	_, sum, err := svc.OrganizerOrders(ctx, "org-1", "ev-1", PageRequest{Query: "  budi  ", Statuses: []domain.OrderStatus{domain.OrderPaid}})
	if err != nil {
		t.Fatal(err)
	}
	f := repo.filters[0]
	if f.OrganizerID != "org-1" || f.EventID != "ev-1" || f.BuyerID != "" || f.Query != "budi" || f.Statuses[0] != domain.OrderPaid {
		t.Fatalf("filter salah: %+v", f)
	}
	if sum.Revenue != 300_000 || sum.TicketsSold != 2 {
		t.Fatalf("ringkasan salah: %+v", sum)
	}
}

func TestCheckInMonitorOwnership(t *testing.T) {
	svc, _ := newSvc()
	ctx := context.Background()
	if _, err := svc.CheckIns(ctx, "org-1", "ev-2"); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("event milik orang lain harus ErrNotFound, dapat %v", err)
	}
	m, err := svc.CheckIns(ctx, "org-1", "ev-1")
	if err != nil {
		t.Fatal(err)
	}
	if m.TotalTickets != 10 || m.CheckedIn != 4 || m.Logs == nil || m.ServerTime.IsZero() {
		t.Fatalf("monitor salah: %+v", m)
	}
}
