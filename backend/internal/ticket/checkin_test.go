package ticket

import (
	"context"
	"errors"
	"testing"
	"time"

	"ztix/internal/domain"
)

type fakeTx struct{ calls int }

func (f *fakeTx) WithinTx(ctx context.Context, fn func(ctx context.Context) error) error {
	f.calls++
	return fn(ctx)
}

// fakeCheckIns menyimpan tiket berdasarkan token dan mencatat setiap log.
type fakeCheckIns struct {
	staff   map[string]bool // "staffID|eventID"
	tickets map[string]*domain.Ticket
	logs    []ScanLog
}

func newFakeCheckIns() *fakeCheckIns {
	return &fakeCheckIns{staff: map[string]bool{}, tickets: map[string]*domain.Ticket{}}
}

func (f *fakeCheckIns) IsStaffOfEvent(_ context.Context, staffID, eventID string) (bool, error) {
	return f.staff[staffID+"|"+eventID], nil
}

func (f *fakeCheckIns) UseTicket(_ context.Context, token, eventID, _ string) (domain.Ticket, error) {
	t, ok := f.tickets[token]
	if !ok || t.EventID != eventID || t.Status != domain.TicketActive {
		return domain.Ticket{}, domain.ErrNotFound
	}
	now := time.Now()
	t.Status, t.CheckedInAt = domain.TicketUsed, &now
	return *t, nil
}

func (f *fakeCheckIns) FindByToken(_ context.Context, token string) (domain.Ticket, error) {
	t, ok := f.tickets[token]
	if !ok {
		return domain.Ticket{}, domain.ErrNotFound
	}
	return *t, nil
}

func (f *fakeCheckIns) LogScan(_ context.Context, s ScanLog) error {
	f.logs = append(f.logs, s)
	return nil
}

func setupCheckIn() (*CheckInService, *fakeCheckIns, *fakeTx) {
	repo := newFakeCheckIns()
	repo.staff["staff-1|ev-1"] = true
	repo.tickets["tok-a"] = &domain.Ticket{ID: "t-a", EventID: "ev-1", ZoneName: "Tribun A", SeatLabel: "A5", Status: domain.TicketActive}
	repo.tickets["tok-other"] = &domain.Ticket{ID: "t-other", EventID: "ev-2", Status: domain.TicketActive}
	tx := &fakeTx{}
	return NewCheckInService(repo, tx), repo, tx
}

func TestCheckInLogsValidScan(t *testing.T) {
	svc, repo, tx := setupCheckIn()
	res, err := svc.CheckIn(context.Background(), "staff-1", "ev-1", "tok-a")
	if err != nil || !res.Valid {
		t.Fatalf("scan pertama harus valid: %+v %v", res, err)
	}
	if tx.calls != 1 {
		t.Fatalf("update tiket dan log harus satu transaksi, WithinTx dipanggil %d kali", tx.calls)
	}
	want := ScanLog{EventID: "ev-1", TicketID: "t-a", StaffID: "staff-1", Outcome: OutcomeValid}
	if len(repo.logs) != 1 || repo.logs[0] != want {
		t.Fatalf("log = %+v, want %+v", repo.logs, want)
	}
}

// AC-04: QR yang sama dua kali ditolak, dan percobaan kedua tetap tercatat.
func TestCheckInWritesLogForRejectedScan(t *testing.T) {
	svc, repo, _ := setupCheckIn()
	ctx := context.Background()
	if _, err := svc.CheckIn(ctx, "staff-1", "ev-1", "tok-a"); err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		token, reason, ticketID string
	}{
		{"tok-a", OutcomeAlreadyUsed, "t-a"},
		{"tok-tidak-ada", OutcomeNotFound, ""},
		// Tiket event lain tidak boleh tercatat dengan ID-nya.
		{"tok-other", OutcomeWrongEvent, ""},
	}
	for _, c := range cases {
		res, err := svc.CheckIn(ctx, "staff-1", "ev-1", c.token)
		if err != nil || res.Valid || res.Reason != c.reason {
			t.Fatalf("%s: hasil %+v %v, want reason %s", c.token, res, err, c.reason)
		}
		got := repo.logs[len(repo.logs)-1]
		want := ScanLog{EventID: "ev-1", TicketID: c.ticketID, StaffID: "staff-1", Outcome: c.reason}
		if got != want {
			t.Fatalf("%s: log = %+v, want %+v", c.token, got, want)
		}
	}
	if len(repo.logs) != 4 {
		t.Fatalf("setiap pindaian harus tercatat, dapat %d log", len(repo.logs))
	}
}

// Petugas yang dicabut (atau tidak pernah ditugaskan) ditolak tanpa log.
func TestRemovedStaffCannotCheckIn(t *testing.T) {
	svc, repo, _ := setupCheckIn()
	delete(repo.staff, "staff-1|ev-1")
	_, err := svc.CheckIn(context.Background(), "staff-1", "ev-1", "tok-a")
	if !errors.Is(err, domain.ErrForbidden) {
		t.Fatalf("harus ErrForbidden, dapat %v", err)
	}
	if len(repo.logs) != 0 {
		t.Fatal("scan dari petugas yang tidak ditugaskan tidak boleh tercatat")
	}
	if repo.tickets["tok-a"].Status != domain.TicketActive {
		t.Fatal("tiket tidak boleh berubah")
	}
}
