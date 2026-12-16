package event

import (
	"context"
	"errors"
	"testing"
	"time"

	"ztix/internal/domain"
)

// rulesRepo menambah perilaku yang dibutuhkan test aturan bisnis di atas
// zoneRepo: layout terkunci, template per penyelenggara, blokir kursi, dan
// UPDATE status bersyarat yang meniru CatalogRepository.SetEventStatus.
type rulesRepo struct {
	*zoneRepo
	locked    bool
	templates map[string]map[string]LayoutInput // organizerID -> templateID -> layout
	seatSaved []int                              // jumlah kursi setiap zona yang disimpan
	blocked   []string
	status    domain.EventStatus
	audits    []string
}

func newRulesRepo() *rulesRepo {
	return &rulesRepo{
		zoneRepo:  &zoneRepo{ownerRepo: ownerRepo{ev: domain.Event{ID: "e1", OrganizerID: "org-a", Status: domain.EventDraft}}},
		templates: map[string]map[string]LayoutInput{},
		status:    domain.EventDraft,
	}
}

func (r *rulesRepo) IsLayoutLocked(context.Context, string) (bool, error) { return r.locked, nil }

func (r *rulesRepo) InsertSeatedZone(ctx context.Context, z domain.Zone, seats []GeneratedSeat, tpl string) error {
	r.seatSaved = append(r.seatSaved, len(seats))
	return r.zoneRepo.InsertSeatedZone(ctx, z, seats, tpl)
}

func (r *rulesRepo) GetTemplate(_ context.Context, organizerID, templateID string) (LayoutInput, error) {
	t, ok := r.templates[organizerID][templateID]
	if !ok {
		return LayoutInput{}, domain.ErrNotFound // template milik orang lain tidak terlihat
	}
	// Salinan, seperti hasil query: perubahan template sesudahnya tidak ikut.
	return LayoutInput{Cells: append([]string(nil), t.Cells...)}, nil
}

func (r *rulesRepo) SaveTemplate(_ context.Context, organizerID, name string, _, _ int, in LayoutInput) (string, error) {
	if r.templates[organizerID] == nil {
		r.templates[organizerID] = map[string]LayoutInput{}
	}
	id := "tpl-" + name
	r.templates[organizerID][id] = LayoutInput{Cells: append([]string(nil), in.Cells...)}
	return id, nil
}

func (r *rulesRepo) SetSeatBlocked(_ context.Context, _, seatID string, blocked bool) error {
	if blocked {
		r.blocked = append(r.blocked, seatID)
	}
	return nil
}

func (r *rulesRepo) SetEventStatus(_ context.Context, _ string, from []domain.EventStatus, to domain.EventStatus, _ string) error {
	for _, f := range from {
		if r.status == f {
			r.status = to
			return nil
		}
	}
	return domain.ErrInvalidState // sama dengan mustOne bila tidak ada baris yang berubah
}

func (r *rulesRepo) Audit(_ context.Context, _, action, target string, _ map[string]any) error {
	r.audits = append(r.audits, action+":"+target)
	return nil
}

// AC-06, AS-04: durasi hold hanya 10-30 menit dan batas tiket per order 1-10.
func TestCreateEventHoldAndLimitRange(t *testing.T) {
	ctx := context.Background()
	s := NewService(newRulesRepo(), directTx{})
	now := time.Now()
	base := EventInput{Title: "Konser", VenueName: "Aula", StartAt: now.Add(48 * time.Hour),
		SalesStart: now, SalesEnd: now.Add(24 * time.Hour), VenueCapacity: 100}

	cases := []struct {
		hold, limit int
		ok          bool
	}{
		{9, 4, false}, {10, 4, true}, {30, 4, true}, {31, 4, false},
		{15, -1, false}, {15, 1, true}, {15, 10, true}, {15, 11, false},
	}
	for _, c := range cases {
		in := base
		in.HoldMinutes, in.MaxTicketsPerOrder = c.hold, c.limit
		_, err := s.CreateEvent(ctx, "org-a", in)
		if c.ok && err != nil {
			t.Fatalf("hold %d, batas %d harus diterima: %v", c.hold, c.limit, err)
		}
		if !c.ok && !errors.Is(err, domain.ErrInvalidInput) {
			t.Fatalf("hold %d, batas %d harus ditolak ErrInvalidInput, dapat %v", c.hold, c.limit, err)
		}
	}
	// Nilai kosong memakai bawaan 15 menit dan 4 tiket.
	e, err := s.CreateEvent(ctx, "org-a", base)
	if err != nil || e.HoldMinutes != domain.HoldMinutesDefault || e.MaxTicketsPerOrder != domain.MaxTicketsPerOrderDefault {
		t.Fatalf("nilai bawaan salah: hold %d batas %d %v", e.HoldMinutes, e.MaxTicketsPerOrder, err)
	}
}

// AC-07, AS-08: setelah ada tiket terjual, zona kursi baru ditolak, tetapi
// memblokir kursi yang belum terjual tetap bisa.
func TestLayoutLockedRejectsNewSeatedZoneButAllowsBlock(t *testing.T) {
	ctx := context.Background()
	repo := newRulesRepo()
	repo.zone = domain.Zone{ID: "z1", EventID: "e1", Type: domain.ZoneSeated}
	repo.locked = true
	s := NewService(repo, directTx{})

	in := SeatedZoneInput{Name: "Balkon", Layout: LayoutInput{Cells: []string{"RR"}}}
	if _, err := s.AddSeatedZone(ctx, "org-a", "e1", in); !errors.Is(err, domain.ErrInvalidState) {
		t.Fatalf("layout terkunci harus ditolak ErrInvalidState, dapat %v", err)
	}
	if len(repo.saved) != 0 {
		t.Fatal("zona tidak boleh tersimpan saat layout terkunci")
	}
	if err := s.SetSeatBlocked(ctx, "org-a", "z1", "s1", true); err != nil || len(repo.blocked) != 1 {
		t.Fatalf("blokir kursi harus tetap bisa saat layout terkunci: %v", err)
	}
}

// FR-05, AC-08, AS-03: template disimpan, dipakai sebagai salinan, dan hanya
// terlihat oleh pemiliknya.
func TestSeatedZoneFromTemplateIsCopied(t *testing.T) {
	ctx := context.Background()
	repo := newRulesRepo()
	s := NewService(repo, directTx{})

	// Simpan layout 2x3 sebagai template saat membuat zona pertama.
	first := SeatedZoneInput{Name: "Tribun", Layout: LayoutInput{Cells: []string{"RRR", "VVV"}}, SaveAsTemplate: "Aula"}
	if _, err := s.AddSeatedZone(ctx, "org-a", "e1", first); err != nil {
		t.Fatal(err)
	}
	if _, ok := repo.templates["org-a"]["tpl-Aula"]; !ok {
		t.Fatal("template harus tersimpan atas nama penyelenggara")
	}

	// Zona kedua memakai template; layout di body diabaikan.
	second := SeatedZoneInput{Name: "Tribun B", TemplateID: "tpl-Aula", Layout: LayoutInput{Cells: []string{"R"}}}
	z, err := s.AddSeatedZone(ctx, "org-a", "e1", second)
	if err != nil || z.Rows != 2 || z.Columns != 3 || repo.seatSaved[1] != 6 {
		t.Fatalf("zona dari template harus 2x3 dengan 6 kursi: %+v %v %v", z, repo.seatSaved, err)
	}

	// AC-08: template diubah sesudahnya, zona yang sudah ada tetap 6 kursi.
	repo.templates["org-a"]["tpl-Aula"] = LayoutInput{Cells: []string{"R"}}
	if repo.seatSaved[1] != 6 || len(repo.saved) != 2 || repo.saved[1].Rows != 2 {
		t.Fatal("perubahan template tidak boleh mengubah zona yang sudah dibuat")
	}

	// Template milik penyelenggara lain dijawab tidak ditemukan.
	repo.ev.OrganizerID = "org-b"
	if _, err := s.AddSeatedZone(ctx, "org-b", "e1", second); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("template orang lain harus ErrNotFound, dapat %v", err)
	}
}

// AC-10: hanya event Menunggu Review yang bisa diputuskan admin, dan setiap
// keputusan sah tercatat sekali di audit log.
func TestReviewOnlyPendingEventIsAudited(t *testing.T) {
	ctx := context.Background()
	repo := newRulesRepo()
	s := NewService(repo, directTx{})

	for _, st := range []domain.EventStatus{domain.EventDraft, domain.EventPublished, domain.EventFinished} {
		repo.status = st
		if err := s.Review(ctx, "admin", "e1", true); !errors.Is(err, domain.ErrInvalidState) {
			t.Fatalf("event %s tidak boleh diputuskan, dapat %v", st, err)
		}
	}
	if len(repo.audits) != 0 {
		t.Fatalf("keputusan yang ditolak tidak boleh tercatat: %v", repo.audits)
	}

	repo.status = domain.EventPendingReview
	if err := s.Review(ctx, "admin", "e1", false); err != nil || repo.status != domain.EventDraft {
		t.Fatalf("kembalikan ke draft gagal: %s %v", repo.status, err)
	}
	repo.status = domain.EventPendingReview
	if err := s.Review(ctx, "admin", "e1", true); err != nil || repo.status != domain.EventPublished {
		t.Fatalf("setujui gagal: %s %v", repo.status, err)
	}
	if len(repo.audits) != 2 || repo.audits[0] != "event.review:e1" {
		t.Fatalf("dua keputusan sah harus tercatat dua kali: %v", repo.audits)
	}
	// Event yang sudah tayang tidak bisa disetujui ulang.
	if err := s.Review(ctx, "admin", "e1", true); !errors.Is(err, domain.ErrInvalidState) || len(repo.audits) != 2 {
		t.Fatalf("setujui ulang harus ditolak tanpa audit baru: %v %v", err, repo.audits)
	}
}
