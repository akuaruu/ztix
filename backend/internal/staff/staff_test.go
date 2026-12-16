package staff

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"ztix/internal/domain"
)

type fakeTx struct{}

func (fakeTx) WithinTx(ctx context.Context, fn func(ctx context.Context) error) error { return fn(ctx) }

type fakeRepo struct {
	owners      map[string]string      // eventID -> organizerID
	users       map[string]domain.User // email -> user
	createdBy   map[string]string      // userID -> organizerID
	assignments map[string]bool        // "eventID|userID"
	sessions    map[string]int         // userID -> jumlah session
	events      []AssignedEvent
	audits      []string
}

func newFakeRepo() *fakeRepo {
	return &fakeRepo{
		owners:      map[string]string{"ev-1": "org-1", "ev-2": "org-1", "ev-x": "org-2"},
		users:       map[string]domain.User{"sudah@contoh.id": {ID: "u-old", Email: "sudah@contoh.id", Role: domain.RoleCheckInStaff}},
		createdBy:   map[string]string{},
		assignments: map[string]bool{},
		sessions:    map[string]int{},
	}
}

func (f *fakeRepo) EventOrganizer(_ context.Context, eventID string) (string, error) {
	o, ok := f.owners[eventID]
	if !ok {
		return "", domain.ErrNotFound
	}
	return o, nil
}

func (f *fakeRepo) ListMembers(context.Context, string) ([]Member, error) { return nil, nil }

func (f *fakeRepo) GetMember(_ context.Context, eventID, userID string) (Member, error) {
	if !f.assignments[eventID+"|"+userID] {
		return Member{}, domain.ErrNotFound
	}
	for _, u := range f.users {
		if u.ID == userID {
			return Member{ID: u.ID, Name: u.Name, Email: u.Email, AssignedAt: time.Now()}, nil
		}
	}
	return Member{}, domain.ErrNotFound
}

func (f *fakeRepo) CreateStaffUser(_ context.Context, u domain.User, createdBy string) error {
	if _, ok := f.users[u.Email]; ok {
		return domain.ErrEmailTaken
	}
	f.users[u.Email] = u
	f.createdBy[u.ID] = createdBy
	return nil
}

func (f *fakeRepo) Assign(_ context.Context, eventID, userID, _ string) error {
	f.assignments[eventID+"|"+userID] = true
	return nil
}

func (f *fakeRepo) Unassign(_ context.Context, eventID, userID string) error {
	k := eventID + "|" + userID
	if !f.assignments[k] {
		return domain.ErrNotFound
	}
	delete(f.assignments, k)
	return nil
}

func (f *fakeRepo) CountAssignments(_ context.Context, userID string) (int, error) {
	n := 0
	for k := range f.assignments {
		if strings.HasSuffix(k, "|"+userID) {
			n++
		}
	}
	return n, nil
}

func (f *fakeRepo) DeleteUserSessions(_ context.Context, userID string) error {
	delete(f.sessions, userID)
	return nil
}

func (f *fakeRepo) ListAssignedEvents(context.Context, string) ([]AssignedEvent, error) {
	return f.events, nil
}

func (f *fakeRepo) Audit(_ context.Context, _, action, target string, _ map[string]any) error {
	f.audits = append(f.audits, action+":"+target)
	return nil
}

func newSvc() (*Service, *fakeRepo) {
	r := newFakeRepo()
	s := NewService(r, fakeTx{})
	// PBKDF2 600.000 iterasi terlalu lambat untuk test; yang diuji di sini alurnya.
	s.hash = func(pw string) (string, error) { return "hash-of-" + pw, nil }
	return s, r
}

var validInput = AccountInput{Name: "Budi", Email: "Budi@Contoh.id ", Password: "rahasia-panjang"}

func TestCreateStaffAccountRoleFixed(t *testing.T) {
	svc, repo := newSvc()
	m, err := svc.CreateAccount(context.Background(), "org-1", "ev-1", validInput)
	if err != nil {
		t.Fatal(err)
	}
	u, ok := repo.users["budi@contoh.id"]
	if !ok {
		t.Fatal("email harus disimpan dalam huruf kecil tanpa spasi")
	}
	if u.Role != domain.RoleCheckInStaff || !u.Verified {
		t.Fatalf("akun harus CHECKIN_STAFF, dapat %s", u.Role)
	}
	if u.PasswordHash == validInput.Password || u.PasswordHash == "" {
		t.Fatal("password harus di-hash")
	}
	if repo.createdBy[u.ID] != "org-1" {
		t.Fatal("pembuat akun harus dicatat")
	}
	if !repo.assignments["ev-1|"+u.ID] || m.ID != u.ID {
		t.Fatal("akun baru harus langsung ditugaskan ke event")
	}
	if len(repo.audits) != 1 || repo.audits[0] != "staff.create:"+u.ID {
		t.Fatalf("audit log salah: %v", repo.audits)
	}
}

func TestCreateStaffAccountEmailTaken(t *testing.T) {
	svc, repo := newSvc()
	in := validInput
	in.Email = "sudah@contoh.id"
	if _, err := svc.CreateAccount(context.Background(), "org-1", "ev-1", in); !errors.Is(err, domain.ErrEmailTaken) {
		t.Fatalf("harus ErrEmailTaken, dapat %v", err)
	}
	if len(repo.assignments) != 0 || len(repo.audits) != 0 {
		t.Fatal("gagal membuat akun tidak boleh menugaskan atau mencatat audit")
	}
}

func TestCreateStaffAccountValidation(t *testing.T) {
	svc, repo := newSvc()
	ctx := context.Background()
	bad := []AccountInput{
		{Name: "", Email: "a@contoh.id", Password: "rahasia-panjang"},
		{Name: "Budi", Email: "bukan-email", Password: "rahasia-panjang"},
		{Name: "Budi", Email: "Budi <budi@contoh.id>", Password: "rahasia-panjang"},
		{Name: "Budi", Email: "budi@contoh.id", Password: "pendek"},
	}
	for _, in := range bad {
		if _, err := svc.CreateAccount(ctx, "org-1", "ev-1", in); !errors.Is(err, domain.ErrInvalidInput) {
			t.Fatalf("%+v: harus ErrInvalidInput, dapat %v", in, err)
		}
	}
	if _, err := svc.CreateAccount(ctx, "org-1", "ev-x", validInput); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("event milik orang lain harus ErrNotFound, dapat %v", err)
	}
	if len(repo.users) != 1 {
		t.Fatal("tidak boleh ada akun yang dibuat")
	}
}

func TestRemoveStaffRevokesSessionsWhenUnassigned(t *testing.T) {
	svc, repo := newSvc()
	ctx := context.Background()
	repo.assignments["ev-1|u-old"] = true
	repo.assignments["ev-2|u-old"] = true
	repo.sessions["u-old"] = 2

	if err := svc.Remove(ctx, "org-1", "ev-1", "u-old"); err != nil {
		t.Fatal(err)
	}
	if repo.sessions["u-old"] != 2 {
		t.Fatal("session tetap ada selama petugas masih ditugaskan di event lain")
	}
	if err := svc.Remove(ctx, "org-1", "ev-2", "u-old"); err != nil {
		t.Fatal(err)
	}
	if _, ok := repo.sessions["u-old"]; ok {
		t.Fatal("session harus dihapus saat petugas tidak lagi ditugaskan")
	}
	if err := svc.Remove(ctx, "org-1", "ev-2", "u-old"); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("mencabut yang sudah dicabut harus ErrNotFound, dapat %v", err)
	}
	if err := svc.Remove(ctx, "org-1", "ev-x", "u-old"); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("event milik orang lain harus ErrNotFound, dapat %v", err)
	}
}

func TestStaffEventsOnlyAssignedPublished(t *testing.T) {
	svc, repo := newSvc()
	repo.events = []AssignedEvent{
		{ID: "a", Status: domain.EventPublished},
		{ID: "b", Status: domain.EventDraft},
		{ID: "c", Status: domain.EventFinished},
	}
	got, err := svc.AssignedEvents(context.Background(), "u-old")
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].ID != "a" {
		t.Fatalf("hanya event tayang yang boleh tampil, dapat %+v", got)
	}
}
