package event

import (
	"context"
	"errors"
	"testing"
	"time"

	"ztix/internal/domain"
)

func TestBuildSeats(t *testing.T) {
	rows, cols, seats, err := BuildSeats(LayoutInput{Cells: []string{"VV.VV", "RR.RX"}})
	if err != nil {
		t.Fatal(err)
	}
	if rows != 2 || cols != 5 || len(seats) != 8 {
		t.Fatalf("rows=%d cols=%d seats=%d", rows, cols, len(seats))
	}
	// Lorong tidak diberi nomor: kursi setelah lorong di baris A bernomor 3.
	if s := seats[2]; s.RowLabel != "A" || s.Number != 3 || s.GridCol != 3 || s.Class != domain.SeatVIP {
		t.Fatalf("kursi ke-3 salah: %+v", s)
	}
	if last := seats[7]; last.RowLabel != "B" || !last.Blocked {
		t.Fatalf("kursi terakhir harus diblokir: %+v", last)
	}
}

func TestBuildSeatsRejectsBadGrid(t *testing.T) {
	bad := []LayoutInput{
		{Cells: nil},
		{Cells: []string{"RR", "R"}},  // panjang baris berbeda
		{Cells: []string{"RZ"}},       // karakter tidak dikenal
		{Cells: []string{"..", ".."}}, // tanpa kursi
		{Cells: []string{"RR", "RR"}, RowLabels: []string{"A", "A"}}, // label ganda
	}
	for i, in := range bad {
		if _, _, _, err := BuildSeats(in); !errors.Is(err, domain.ErrInvalidInput) {
			t.Fatalf("kasus %d harus ditolak, dapat %v", i, err)
		}
	}
}

func TestDefaultRowLabel(t *testing.T) {
	for i, want := range map[int]string{0: "A", 25: "Z", 26: "AA", 27: "AB"} {
		if got := defaultRowLabel(i); got != want {
			t.Fatalf("%d -> %s, harus %s", i, got, want)
		}
	}
}

// ownerRepo hanya mengisi method yang dipakai test; method lain akan panic bila terpanggil.
type ownerRepo struct {
	Repository
	ev   domain.Event
	zone domain.Zone
}

func (r ownerRepo) GetEvent(context.Context, string) (domain.Event, error) { return r.ev, nil }
func (r ownerRepo) GetZone(context.Context, string) (domain.Zone, error)   { return r.zone, nil }
func (r ownerRepo) ListZones(context.Context, string) ([]domain.Zone, error) {
	return []domain.Zone{r.zone}, nil
}
func (r ownerRepo) SeatMap(context.Context, string) ([]SeatView, []*time.Time, error) {
	return []SeatView{{ID: "s1", Status: domain.SeatAvailable}}, []*time.Time{nil}, nil
}

// zoneRepo mencatat zona yang disimpan dan menghitung kapasitas terpakai
// seperti repository PostgreSQL: kursi ditambah kuota berdiri.
type zoneRepo struct {
	ownerRepo
	saved  []domain.Zone
	limit  *int
	used   int
	events []domain.Event
}

func (r *zoneRepo) IsLayoutLocked(context.Context, string) (bool, error) { return false, nil }
func (r *zoneRepo) InsertSeatedZone(_ context.Context, z domain.Zone, seats []GeneratedSeat, _ string) error {
	r.saved = append(r.saved, z)
	r.used += len(seats)
	return nil
}
func (r *zoneRepo) InsertStandingZone(_ context.Context, z domain.Zone) error {
	r.saved = append(r.saved, z)
	r.used += z.Capacity
	return nil
}
func (r *zoneRepo) LockCapacity(context.Context, string) (*int, int, error) {
	return r.limit, r.used, nil
}
func (r *zoneRepo) InsertEvent(_ context.Context, e domain.Event) error {
	r.events = append(r.events, e)
	return nil
}

func TestBuildSeatsStageCells(t *testing.T) {
	cells := []string{
		"RSSSR",
		"R.S.R",
		"R.S.R",
	}
	_, _, seats, err := BuildSeats(LayoutInput{Cells: cells})
	if err != nil {
		t.Fatal(err)
	}
	// Sel S bukan kursi dan tidak diberi nomor: kursi kanan baris A bernomor 2.
	if len(seats) != 6 || seats[1].RowLabel != "A" || seats[1].Number != 2 || seats[1].GridCol != 4 {
		t.Fatalf("kursi salah: %+v", seats)
	}
	areas := StageAreas(cells)
	want := []domain.StageArea{{Row: 0, Col: 1, Rows: 1, Cols: 3}, {Row: 1, Col: 2, Rows: 2, Cols: 1}}
	if len(areas) != len(want) || areas[0] != want[0] || areas[1] != want[1] {
		t.Fatalf("panggung bentuk T harus jadi dua persegi %+v, dapat %+v", want, areas)
	}
	if got := StageAreas([]string{"SS", "SS", "RR"}); len(got) != 1 || got[0] != (domain.StageArea{Row: 0, Col: 0, Rows: 2, Cols: 2}) {
		t.Fatalf("blok S 2x2 harus satu persegi, dapat %+v", got)
	}
	if got := StageAreas([]string{"RR"}); len(got) != 0 {
		t.Fatalf("tanpa S tidak ada panggung, dapat %+v", got)
	}
}

func TestSeatedZoneRejectsScatteredStage(t *testing.T) {
	repo := &zoneRepo{ownerRepo: ownerRepo{ev: domain.Event{ID: "e1", OrganizerID: "org-a", Status: domain.EventDraft}}}
	s := NewService(repo, directTx{})
	// Pola papan catur menghasilkan 12 persegi S, lebih dari batas 10.
	cells := []string{"SRSRSRSRSRSR", "RSRSRSRSRSRS"}
	in := SeatedZoneInput{Name: "Tribun", Layout: LayoutInput{Cells: cells}}
	if _, err := s.AddSeatedZone(context.Background(), "org-a", "e1", in); !errors.Is(err, domain.ErrInvalidInput) {
		t.Fatalf("panggung yang terpecah lebih dari %d bagian harus ditolak, dapat %v", domain.MaxStageAreas, err)
	}
	in.Layout.Cells = []string{"RSSR", "RRRR"}
	z, err := s.AddSeatedZone(context.Background(), "org-a", "e1", in)
	if err != nil || len(z.StageAreas) != 1 || len(repo.saved) != 1 || len(repo.saved[0].StageAreas) != 1 {
		t.Fatalf("panggung tengah harus tersimpan: %+v %v", z.StageAreas, err)
	}
}

func TestVenueCapacity(t *testing.T) {
	ctx := context.Background()
	repo := &zoneRepo{ownerRepo: ownerRepo{ev: domain.Event{ID: "e1", OrganizerID: "org-a", Status: domain.EventDraft}}}
	s := NewService(repo, directTx{})

	now := time.Now()
	ev := EventInput{Title: "Konser", VenueName: "Aula", StartAt: now.Add(48 * time.Hour),
		SalesStart: now, SalesEnd: now.Add(24 * time.Hour)}
	for _, c := range []int{0, -1, domain.VenueCapacityMax + 1} {
		ev.VenueCapacity = c
		if _, err := s.CreateEvent(ctx, "org-a", ev); !errors.Is(err, domain.ErrInvalidInput) {
			t.Fatalf("kapasitas %d harus ditolak, dapat %v", c, err)
		}
	}
	ev.VenueCapacity = 10
	if e, err := s.CreateEvent(ctx, "org-a", ev); err != nil || e.VenueCapacity == nil || *e.VenueCapacity != 10 {
		t.Fatalf("kapasitas 10 harus tersimpan: %+v %v", e.VenueCapacity, err)
	}

	limit := 10
	repo.limit = &limit
	seated := SeatedZoneInput{Name: "Tribun", Layout: LayoutInput{Cells: []string{"RRX", "RRR"}}} // 6 kursi termasuk yang diblokir
	if _, err := s.AddSeatedZone(ctx, "org-a", "e1", seated); err != nil {
		t.Fatalf("6 dari 10 harus muat: %v", err)
	}
	if _, err := s.AddStandingZone(ctx, "org-a", "e1", StandingZoneInput{Name: "Festival", Capacity: 5}); !errors.Is(err, domain.ErrInvalidInput) {
		t.Fatalf("6 + 5 melebihi 10 dan harus ditolak, dapat %v", err)
	}
	if _, err := s.AddStandingZone(ctx, "org-a", "e1", StandingZoneInput{Name: "Festival", Capacity: 4}); err != nil {
		t.Fatalf("6 + 4 tepat 10 harus diterima: %v", err)
	}
	if _, err := s.AddSeatedZone(ctx, "org-a", "e1", SeatedZoneInput{Name: "Balkon", Layout: LayoutInput{Cells: []string{"R"}}}); !errors.Is(err, domain.ErrInvalidInput) {
		t.Fatalf("kapasitas penuh, zona kursi baru harus ditolak, dapat %v", err)
	}
	if len(repo.saved) != 2 {
		t.Fatalf("zona yang ditolak tidak boleh tersimpan: %d zona", len(repo.saved))
	}

	// Event lama tanpa kapasitas izin tidak divalidasi.
	repo.limit = nil
	if _, err := s.AddStandingZone(ctx, "org-a", "e1", StandingZoneInput{Name: "Tambahan", Capacity: 500}); err != nil {
		t.Fatalf("event tanpa kapasitas tidak boleh ditolak: %v", err)
	}
}

type directTx struct{}

func (directTx) WithinTx(ctx context.Context, fn func(context.Context) error) error { return fn(ctx) }

func TestSeatedZoneStagePosition(t *testing.T) {
	repo := &zoneRepo{ownerRepo: ownerRepo{ev: domain.Event{ID: "e1", OrganizerID: "org-a", Status: domain.EventDraft}}}
	s := NewService(repo, directTx{})
	ctx := context.Background()
	in := SeatedZoneInput{Name: "Tribun", PriceRegular: 50_000, Layout: LayoutInput{Cells: []string{"RR", "RR"}}}

	z, err := s.AddSeatedZone(ctx, "org-a", "e1", in)
	if err != nil || z.StagePosition != domain.StageTop {
		t.Fatalf("tanpa pilihan, panggung harus di atas (TOP): %q %v", z.StagePosition, err)
	}
	for _, p := range []domain.StagePosition{domain.StageBottom, domain.StageLeft, domain.StageRight, domain.StageNone} {
		in.StagePosition = p
		if z, err := s.AddSeatedZone(ctx, "org-a", "e1", in); err != nil || z.StagePosition != p {
			t.Fatalf("posisi %s harus diterima: %q %v", p, z.StagePosition, err)
		}
	}
	in.StagePosition = "top" // huruf kecil tidak dikenali, agar nilai di database seragam
	if _, err := s.AddSeatedZone(ctx, "org-a", "e1", in); !errors.Is(err, domain.ErrInvalidInput) {
		t.Fatalf("posisi tidak dikenal harus ErrInvalidInput, dapat %v", err)
	}
	if len(repo.saved) != 5 || repo.saved[1].StagePosition != domain.StageBottom {
		t.Fatalf("zona tersimpan salah: %+v", repo.saved)
	}
}

func TestOrganizerSeesOwnDraftOnly(t *testing.T) {
	repo := ownerRepo{
		ev:   domain.Event{ID: "e1", OrganizerID: "org-a", Status: domain.EventDraft},
		zone: domain.Zone{ID: "z1", EventID: "e1", Type: domain.ZoneSeated},
	}
	s := NewService(repo, nil)
	ctx := context.Background()

	if _, zones, err := s.GetOwned(ctx, "org-a", "e1"); err != nil || len(zones) != 1 {
		t.Fatalf("pemilik harus bisa melihat event draft, dapat %v", err)
	}
	if _, err := s.OwnedSeatMap(ctx, "org-a", "z1"); err != nil {
		t.Fatalf("pemilik harus bisa melihat peta kursi draft, dapat %v", err)
	}
	if _, _, err := s.GetOwned(ctx, "org-b", "e1"); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("penyelenggara lain harus mendapat NotFound, dapat %v", err)
	}
	if _, err := s.OwnedSeatMap(ctx, "org-b", "z1"); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("peta kursi milik orang lain harus NotFound, dapat %v", err)
	}
	if _, err := s.SeatMap(ctx, "z1"); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("peta kursi publik untuk event draft harus NotFound, dapat %v", err)
	}
}
