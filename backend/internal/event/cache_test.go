package event

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"ztix/internal/cache"
	"ztix/internal/domain"
)

// countingRepo menghitung query ke "database" agar test bisa memastikan
// permintaan berikutnya dilayani dari cache.
type countingRepo struct {
	ownerRepo
	mu       sync.Mutex
	calls    map[string]int
	heldTill *time.Time
	// finishCutoff dicatat oleh FinishStartedBefore.
	finishCutoff time.Time
}

func (r *countingRepo) hit(name string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.calls[name]++
}

func (r *countingRepo) count(name string) int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.calls[name]
}

func (r *countingRepo) GetEvent(ctx context.Context, id string) (domain.Event, error) {
	r.hit("GetEvent")
	return r.ownerRepo.GetEvent(ctx, id)
}

func (r *countingRepo) SeatMap(context.Context, string) ([]SeatView, []*time.Time, error) {
	r.hit("SeatMap")
	return []SeatView{{ID: "s1", Status: domain.SeatHeld}}, []*time.Time{r.heldTill}, nil
}

func (r *countingRepo) ListPublished(context.Context, time.Time) ([]domain.Event, error) {
	r.hit("ListPublished")
	return []domain.Event{r.ev}, nil
}

func (r *countingRepo) SetEventStatus(_ context.Context, _ string, _ []domain.EventStatus, to domain.EventStatus, _ string) error {
	r.ev.Status = to
	return nil
}

func (r *countingRepo) Audit(context.Context, string, string, string, map[string]any) error {
	return nil
}

func (r *countingRepo) FinishStartedBefore(_ context.Context, cutoff time.Time, limit int) ([]string, error) {
	r.hit("FinishStartedBefore")
	r.mu.Lock()
	defer r.mu.Unlock()
	r.finishCutoff = cutoff
	if r.ev.Status != domain.EventPublished || r.ev.StartAt.After(cutoff) || limit < 1 {
		return nil, nil
	}
	r.ev.Status = domain.EventFinished
	return []string{r.ev.ID}, nil
}

func newCachedService(status domain.EventStatus) (*Service, *countingRepo, *time.Time) {
	now := time.Date(2026, 12, 14, 10, 0, 0, 0, time.UTC)
	held := now.Add(time.Minute)
	repo := &countingRepo{
		ownerRepo: ownerRepo{
			ev:   domain.Event{ID: "e1", OrganizerID: "org-a", Status: status},
			zone: domain.Zone{ID: "z1", EventID: "e1", Type: domain.ZoneSeated},
		},
		calls:    map[string]int{},
		heldTill: &held,
	}
	s := NewService(repo, directTx{})
	s.UseCache(cache.New(cache.NewMemory(), nil))
	s.now = func() time.Time { return now }
	return s, repo, &now
}

// Peta kursi publik dilayani dari cache, lazy expiry (T4) tetap dihitung saat
// dibaca, dan ZoneChanged memaksa pembacaan ulang dari database.
func TestSeatMapCacheKeepsLazyExpiry(t *testing.T) {
	s, repo, now := newCachedService(domain.EventPublished)
	ctx := context.Background()
	seats, err := s.SeatMap(ctx, "z1")
	if err != nil || seats[0].Status != domain.SeatHeld {
		t.Fatalf("kursi harus HELD: %+v %v", seats, err)
	}
	// Hold habis tanpa job berjalan: data dari cache tetap tampil tersedia.
	*now = now.Add(2 * time.Minute)
	seats, err = s.SeatMap(ctx, "z1")
	if err != nil || seats[0].Status != domain.SeatAvailable {
		t.Fatalf("lazy expiry harus berlaku untuk data dari cache: %+v %v", seats, err)
	}
	if repo.count("SeatMap") != 1 {
		t.Fatalf("permintaan kedua harus dari cache, query %d kali", repo.count("SeatMap"))
	}
	s.ZoneChanged(ctx, "e1", "z1")
	if _, err := s.SeatMap(ctx, "z1"); err != nil || repo.count("SeatMap") != 2 {
		t.Fatalf("setelah ZoneChanged peta harus dibaca ulang: %d %v", repo.count("SeatMap"), err)
	}
}

// PRD pertanyaan terbuka 4: event tayang menjadi Selesai setelah start_at +
// EVENT_FINISH_AFTER, lalu langsung hilang dari detail publik walau detailnya
// sempat di-cache.
func TestFinishDueHidesEventImmediately(t *testing.T) {
	s, repo, now := newCachedService(domain.EventPublished)
	ctx := context.Background()
	repo.ev.StartAt = now.Add(-23 * time.Hour)
	if _, _, err := s.GetPublic(ctx, "e1"); err != nil {
		t.Fatal(err)
	}
	if n, err := s.FinishDue(ctx, 24*time.Hour, 100); err != nil || n != 0 {
		t.Fatalf("event yang baru mulai 23 jam lalu belum selesai: %d %v", n, err)
	}
	if want := now.Add(-24 * time.Hour); !repo.finishCutoff.Equal(want) {
		t.Fatalf("batas waktu harus now - 24h = %v, dapat %v", want, repo.finishCutoff)
	}
	if _, _, err := s.GetPublic(ctx, "e1"); err != nil || repo.count("GetEvent") != 1 {
		t.Fatalf("tanpa perubahan, detail tetap dari cache: %d %v", repo.count("GetEvent"), err)
	}

	*now = now.Add(2 * time.Hour)
	if n, err := s.FinishDue(ctx, 24*time.Hour, 100); err != nil || n != 1 {
		t.Fatalf("event yang mulai 25 jam lalu harus selesai: %d %v", n, err)
	}
	if _, _, err := s.GetPublic(ctx, "e1"); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("event Selesai harus langsung hilang dari publik, dapat %v", err)
	}
	if _, err := s.FinishDue(ctx, 0, 100); !errors.Is(err, domain.ErrInvalidInput) {
		t.Fatalf("durasi nol harus ditolak, dapat %v", err)
	}
}

// Event yang belum tayang di-cache sebagai tidak ditemukan, dan persetujuan
// admin langsung menghapus penanda itu.
func TestPublishInvalidatesNegativeCache(t *testing.T) {
	s, repo, _ := newCachedService(domain.EventPendingReview)
	ctx := context.Background()
	for range 2 {
		if _, err := s.SeatMap(ctx, "z1"); !errors.Is(err, domain.ErrNotFound) {
			t.Fatalf("event belum tayang harus NotFound, dapat %v", err)
		}
		if _, _, err := s.GetPublic(ctx, "e1"); !errors.Is(err, domain.ErrNotFound) {
			t.Fatalf("detail event belum tayang harus NotFound, dapat %v", err)
		}
	}
	if repo.count("GetEvent") != 2 {
		t.Fatalf("NotFound harus di-cache, GetEvent dipanggil %d kali", repo.count("GetEvent"))
	}
	if err := s.Review(ctx, "admin", "e1", true); err != nil {
		t.Fatal(err)
	}
	if _, err := s.SeatMap(ctx, "z1"); err != nil {
		t.Fatalf("event yang baru tayang harus langsung terlihat: %v", err)
	}
	if _, _, err := s.GetPublic(ctx, "e1"); err != nil {
		t.Fatalf("detail event yang baru tayang harus langsung terlihat: %v", err)
	}
	if _, err := s.ListPublished(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := s.ListPublished(ctx); err != nil || repo.count("ListPublished") != 1 {
		t.Fatalf("daftar event harus dari cache: %d %v", repo.count("ListPublished"), err)
	}
}
