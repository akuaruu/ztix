// Package event: katalog publik (FR-06), pengelolaan event dan zona oleh
// penyelenggara (FR-03, FR-04, FR-05), peninjauan admin (FR-02), dan
// monitoring penjualan (FR-15).
package event

import (
	"context"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"ztix/internal/domain"
	"ztix/internal/idgen"
)

// ---------- Layout grid (FR-04, AS-02) ----------

// LayoutInput: setiap string di Cells adalah satu baris grid, satu karakter per kolom.
//
//	R = kursi Reguler   V = kursi VIP   . = lorong (tidak jadi kursi)   X = kursi diblokir
//	S = panggung di dalam grid (tidak jadi kursi), misalnya panggung tengah atau catwalk
//
// Contoh 2 baris x 9 kolom dengan lorong di tengah:
//
//	["RRRR.RRRR", "VVVV.VVVV"]
//
// Contoh catwalk di tengah yang menjorok ke penonton:
//
//	["RRR.SSS.RRR", "RRR..S..RRR", "RRR..S..RRR"]
type LayoutInput struct {
	Cells     []string `json:"cells"`
	RowLabels []string `json:"rowLabels,omitempty"` // default A, B, C, ...
}

type GeneratedSeat struct {
	RowLabel string
	Number   int
	GridRow  int
	GridCol  int
	Class    domain.SeatClass
	Blocked  bool
}

const maxGrid = 100

// BuildSeats mengubah grid menjadi daftar kursi. Nomor kursi dihitung per baris
// dari kiri ke kanan, lorong tidak diberi nomor.
func BuildSeats(in LayoutInput) (rows, cols int, seats []GeneratedSeat, err error) {
	rows = len(in.Cells)
	if rows == 0 || rows > maxGrid {
		return 0, 0, nil, fmt.Errorf("%w: jumlah baris 1-%d", domain.ErrInvalidInput, maxGrid)
	}
	cols = len(in.Cells[0])
	if cols == 0 || cols > maxGrid {
		return 0, 0, nil, fmt.Errorf("%w: jumlah kolom 1-%d", domain.ErrInvalidInput, maxGrid)
	}
	if len(in.RowLabels) != 0 && len(in.RowLabels) != rows {
		return 0, 0, nil, fmt.Errorf("%w: jumlah label baris harus sama dengan jumlah baris", domain.ErrInvalidInput)
	}
	seen := map[string]bool{}
	for r, line := range in.Cells {
		if len(line) != cols {
			return 0, 0, nil, fmt.Errorf("%w: baris %d panjangnya berbeda", domain.ErrInvalidInput, r+1)
		}
		label := defaultRowLabel(r)
		if len(in.RowLabels) > 0 {
			label = strings.TrimSpace(in.RowLabels[r])
		}
		if label == "" || seen[label] {
			return 0, 0, nil, fmt.Errorf("%w: label baris kosong atau ganda", domain.ErrInvalidInput)
		}
		seen[label] = true
		num := 0
		for c, ch := range line {
			switch ch {
			case '.', 'S':
				continue
			case 'R', 'V', 'X':
			default:
				return 0, 0, nil, fmt.Errorf("%w: karakter %q di baris %d", domain.ErrInvalidInput, ch, r+1)
			}
			num++
			cls := domain.SeatRegular
			if ch == 'V' {
				cls = domain.SeatVIP
			}
			seats = append(seats, GeneratedSeat{RowLabel: label, Number: num, GridRow: r, GridCol: c, Class: cls, Blocked: ch == 'X'})
		}
	}
	if len(seats) == 0 {
		return 0, 0, nil, fmt.Errorf("%w: layout tidak berisi kursi", domain.ErrInvalidInput)
	}
	return rows, cols, seats, nil
}

// StageAreas menggabungkan sel S menjadi persegi panjang, dipindai baris demi
// baris: deretan S di satu baris menyambung ke persegi di baris atasnya bila
// kolom awal dan lebarnya sama. Bentuk T (catwalk) menjadi dua persegi.
// Grid harus sudah lolos BuildSeats sehingga semua karakternya ASCII.
func StageAreas(cells []string) []domain.StageArea {
	var areas []domain.StageArea
	open := map[[2]int]int{} // (kolom awal, lebar) -> indeks persegi yang berakhir di baris sebelumnya
	for r, line := range cells {
		next := map[[2]int]int{}
		for c := 0; c < len(line); {
			if line[c] != 'S' {
				c++
				continue
			}
			start := c
			for c < len(line) && line[c] == 'S' {
				c++
			}
			key := [2]int{start, c - start}
			if i, ok := open[key]; ok {
				areas[i].Rows++
				next[key] = i
				continue
			}
			areas = append(areas, domain.StageArea{Row: r, Col: start, Rows: 1, Cols: c - start})
			next[key] = len(areas) - 1
		}
		open = next
	}
	return areas
}

func defaultRowLabel(i int) string {
	// A..Z, lalu AA, AB, ...
	label := ""
	for i >= 0 {
		label = string(rune('A'+i%26)) + label
		i = i/26 - 1
	}
	return label
}

// ---------- Repository ----------

type EventInput struct {
	Title              string    `json:"title"`
	VenueName          string    `json:"venueName"`
	StartAt            time.Time `json:"startAt"`
	SalesStart         time.Time `json:"salesStart"`
	SalesEnd           time.Time `json:"salesEnd"`
	MaxTicketsPerOrder int       `json:"maxTicketsPerOrder"`
	HoldMinutes        int       `json:"holdMinutes"`
	// VenueCapacity: kapasitas izin venue, wajib 1 sampai domain.VenueCapacityMax.
	VenueCapacity int `json:"venueCapacity"`
}

type SeatView struct {
	ID       string            `json:"id"`
	RowLabel string            `json:"rowLabel"`
	Number   int               `json:"number"`
	GridRow  int               `json:"gridRow"`
	GridCol  int               `json:"gridCol"`
	Class    domain.SeatClass  `json:"class"`
	Status   domain.SeatStatus `json:"status"`
}

type ZoneStats struct {
	ZoneID   string          `json:"zoneId"`
	ZoneName string          `json:"zoneName"`
	Type     domain.ZoneType `json:"type"`
	Sold     int             `json:"sold"`
	Held     int             `json:"held"`
	Capacity int             `json:"capacity"`
	Revenue  int64           `json:"revenue"`
}

type Repository interface {
	ListPublished(ctx context.Context, now time.Time) ([]domain.Event, error)
	ListByOrganizer(ctx context.Context, organizerID string) ([]domain.Event, error)
	GetEvent(ctx context.Context, id string) (domain.Event, error)
	ListZones(ctx context.Context, eventID string) ([]domain.Zone, error)
	GetZone(ctx context.Context, id string) (domain.Zone, error)
	SeatMap(ctx context.Context, zoneID string) ([]SeatView, []*time.Time, error)
	InsertEvent(ctx context.Context, e domain.Event) error
	InsertSeatedZone(ctx context.Context, z domain.Zone, seats []GeneratedSeat, templateID string) error
	InsertStandingZone(ctx context.Context, z domain.Zone) error
	SetEventStatus(ctx context.Context, id string, from []domain.EventStatus, to domain.EventStatus, reviewer string) error
	IsLayoutLocked(ctx context.Context, eventID string) (bool, error)
	// LockCapacity mengunci baris event (FOR UPDATE) lalu mengembalikan kapasitas
	// izin venue (nil bila belum diisi) dan jumlah kursi ditambah kuota berdiri
	// semua zona. Wajib dipanggil di dalam WithinTx.
	LockCapacity(ctx context.Context, eventID string) (limit *int, used int, err error)
	// CapacityUsed menghitung jumlah kursi ditambah kuota berdiri tanpa mengunci.
	CapacityUsed(ctx context.Context, eventID string) (int, error)
	SetSeatBlocked(ctx context.Context, zoneID, seatID string, blocked bool) error
	SaveTemplate(ctx context.Context, organizerID, name string, rows, cols int, in LayoutInput) (string, error)
	GetTemplate(ctx context.Context, organizerID, templateID string) (LayoutInput, error)
	ListTemplates(ctx context.Context, organizerID string) ([]TemplateSummary, error)
	AddStaff(ctx context.Context, eventID, staffEmail string) error
	Stats(ctx context.Context, eventID string) ([]ZoneStats, error)
	Audit(ctx context.Context, actorID, action, target string, detail map[string]any) error
	// FinishStartedBefore mengubah paling banyak limit event PUBLISHED yang
	// start_at-nya tidak lebih dari cutoff menjadi FINISHED dengan UPDATE
	// bersyarat, mencatatnya di audit log, lalu mengembalikan ID yang berubah.
	FinishStartedBefore(ctx context.Context, cutoff time.Time, limit int) ([]string, error)
}

type TxRunner interface {
	WithinTx(ctx context.Context, fn func(ctx context.Context) error) error
}

type Service struct {
	repo   Repository
	tx     TxRunner
	now    func() time.Time
	stores map[MediaKind]ObjectStore
	log    *slog.Logger
	cache  Cache
}

func NewService(r Repository, tx TxRunner) *Service {
	return &Service{repo: r, tx: tx, now: time.Now, log: slog.Default(), cache: noCache{}}
}

// ---------- Publik (FR-06, FR-07) ----------

// ListPublished dibaca lewat cache. Daftar event jarang berubah, sedangkan
// halaman depan dibuka paling sering.
func (s *Service) ListPublished(ctx context.Context) ([]domain.Event, error) {
	return fetchJSON(ctx, s.cache, keyEventList(), ttlEventList, func(ctx context.Context) ([]domain.Event, error) {
		return s.repo.ListPublished(ctx, s.now())
	})
}

// GetPublic dibaca lewat cache. Event yang belum tayang di-cache sebagai
// "tidak ditemukan" untuk sementara (cache.NegativeTTL).
func (s *Service) GetPublic(ctx context.Context, id string) (domain.Event, []domain.Zone, error) {
	pe, err := fetchJSON(ctx, s.cache, keyEvent(id), ttlEvent, func(ctx context.Context) (publicEvent, error) {
		e, err := s.repo.GetEvent(ctx, id)
		if err != nil {
			return publicEvent{}, err
		}
		if e.Status != domain.EventPublished {
			return publicEvent{}, domain.ErrNotFound
		}
		zones, err := s.repo.ListZones(ctx, id)
		return publicEvent{Event: e, Zones: zones}, err
	})
	return pe.Event, pe.Zones, err
}

// SeatMap menampilkan status kursi dengan lazy expiry (temuan T4): kursi yang
// hold-nya sudah lewat ditampilkan tersedia walaupun job belum berjalan.
// Peta publik dibaca lewat cache ber-TTL 2 detik dan dihapus setiap kali
// OrderService mengubah kursi zona itu (ZoneChanged).
func (s *Service) SeatMap(ctx context.Context, zoneID string) ([]SeatView, error) {
	m, err := fetchJSON(ctx, s.cache, keySeatMap(zoneID), ttlSeatMap, func(ctx context.Context) (publicSeatMap, error) {
		z, err := s.repo.GetZone(ctx, zoneID)
		if err != nil {
			return publicSeatMap{}, err
		}
		e, err := s.repo.GetEvent(ctx, z.EventID)
		if err != nil {
			return publicSeatMap{}, err
		}
		if e.Status != domain.EventPublished || z.Type != domain.ZoneSeated {
			return publicSeatMap{}, domain.ErrNotFound
		}
		seats, heldUntil, err := s.repo.SeatMap(ctx, zoneID)
		return publicSeatMap{EventID: e.ID, Seats: seats, HeldUntil: heldUntil}, err
	})
	if err != nil {
		return nil, err
	}
	return effectiveSeats(m.Seats, m.HeldUntil, s.now()), nil
}

func (s *Service) seatMap(ctx context.Context, zoneID string) ([]SeatView, error) {
	seats, heldUntil, err := s.repo.SeatMap(ctx, zoneID)
	if err != nil {
		return nil, err
	}
	return effectiveSeats(seats, heldUntil, s.now()), nil
}

// effectiveSeats menerapkan lazy expiry: kursi yang hold-nya sudah lewat
// ditampilkan tersedia walaupun job belum berjalan.
func effectiveSeats(seats []SeatView, heldUntil []*time.Time, now time.Time) []SeatView {
	for i := range seats {
		var hu *time.Time
		if i < len(heldUntil) {
			hu = heldUntil[i]
		}
		st := domain.Seat{Status: seats[i].Status, HeldUntil: hu}
		seats[i].Status = st.EffectiveStatus(now)
	}
	return seats
}

// ---------- Penyelenggara (FR-03, FR-04, FR-05) ----------

func (s *Service) owned(ctx context.Context, organizerID, eventID string) (domain.Event, error) {
	e, err := s.repo.GetEvent(ctx, eventID)
	if err != nil {
		return e, err
	}
	if e.OrganizerID != organizerID {
		return domain.Event{}, domain.ErrNotFound
	}
	return e, nil
}

// ListOwned menampilkan event milik penyelenggara, termasuk yang masih draft.
func (s *Service) ListOwned(ctx context.Context, organizerID string) ([]domain.Event, error) {
	return s.repo.ListByOrganizer(ctx, organizerID)
}

// GetOwned menampilkan event milik penyelenggara beserta zonanya, apa pun statusnya.
func (s *Service) GetOwned(ctx context.Context, organizerID, eventID string) (domain.Event, []domain.Zone, error) {
	e, err := s.owned(ctx, organizerID, eventID)
	if err != nil {
		return e, nil, err
	}
	zones, err := s.repo.ListZones(ctx, eventID)
	return e, zones, err
}

// OwnedSeatMap dipakai penyelenggara untuk melihat dan memblokir kursi sebelum
// atau sesudah event tayang.
func (s *Service) OwnedSeatMap(ctx context.Context, organizerID, zoneID string) ([]SeatView, error) {
	z, err := s.repo.GetZone(ctx, zoneID)
	if err != nil {
		return nil, err
	}
	if _, err := s.owned(ctx, organizerID, z.EventID); err != nil {
		return nil, err
	}
	if z.Type != domain.ZoneSeated {
		return nil, domain.ErrNotFound
	}
	return s.seatMap(ctx, zoneID)
}

func (s *Service) CreateEvent(ctx context.Context, organizerID string, in EventInput) (domain.Event, error) {
	if in.HoldMinutes == 0 {
		in.HoldMinutes = domain.HoldMinutesDefault
	}
	if in.MaxTicketsPerOrder == 0 {
		in.MaxTicketsPerOrder = domain.MaxTicketsPerOrderDefault
	}
	switch {
	case strings.TrimSpace(in.Title) == "" || strings.TrimSpace(in.VenueName) == "":
		return domain.Event{}, fmt.Errorf("%w: judul dan venue wajib diisi", domain.ErrInvalidInput)
	case in.HoldMinutes < domain.HoldMinutesMin || in.HoldMinutes > domain.HoldMinutesMax:
		return domain.Event{}, fmt.Errorf("%w: durasi hold %d-%d menit (AS-04)", domain.ErrInvalidInput, domain.HoldMinutesMin, domain.HoldMinutesMax)
	case in.MaxTicketsPerOrder < 1 || in.MaxTicketsPerOrder > domain.MaxTicketsPerOrderLimit:
		return domain.Event{}, fmt.Errorf("%w: batas tiket per order 1-%d", domain.ErrInvalidInput, domain.MaxTicketsPerOrderLimit)
	case !in.SalesStart.Before(in.SalesEnd) || in.SalesEnd.After(in.StartAt):
		return domain.Event{}, fmt.Errorf("%w: periode penjualan tidak valid", domain.ErrInvalidInput)
	case in.VenueCapacity < 1 || in.VenueCapacity > domain.VenueCapacityMax:
		return domain.Event{}, fmt.Errorf("%w: kapasitas izin venue wajib diisi, 1-%d orang", domain.ErrInvalidInput, domain.VenueCapacityMax)
	}
	capacity := in.VenueCapacity
	e := domain.Event{
		ID: idgen.UUID(), OrganizerID: organizerID, Title: in.Title, VenueName: in.VenueName,
		StartAt: in.StartAt, SalesStart: in.SalesStart, SalesEnd: in.SalesEnd,
		Status: domain.EventDraft, MaxTicketsPerOrder: in.MaxTicketsPerOrder, HoldMinutes: in.HoldMinutes,
		VenueCapacity: &capacity,
	}
	return e, s.repo.InsertEvent(ctx, e)
}

type SeatedZoneInput struct {
	Name         string      `json:"name"`
	PriceRegular int64       `json:"priceRegular"`
	PriceVIP     int64       `json:"priceVip"`
	Layout       LayoutInput `json:"layout"`
	// StagePosition: sisi grid tempat panggung (TOP, BOTTOM, LEFT, RIGHT, NONE). Kosong berarti TOP.
	StagePosition  domain.StagePosition `json:"stagePosition,omitempty"`
	TemplateID     string               `json:"templateId,omitempty"`     // pakai template (disalin, AS-03)
	SaveAsTemplate string               `json:"saveAsTemplate,omitempty"` // simpan layout ini sebagai template
}

func (s *Service) AddSeatedZone(ctx context.Context, organizerID, eventID string, in SeatedZoneInput) (domain.Zone, error) {
	if _, err := s.owned(ctx, organizerID, eventID); err != nil {
		return domain.Zone{}, err
	}
	if locked, err := s.repo.IsLayoutLocked(ctx, eventID); err != nil {
		return domain.Zone{}, err
	} else if locked {
		return domain.Zone{}, fmt.Errorf("%w: layout terkunci karena tiket sudah terjual (AS-08)", domain.ErrInvalidState)
	}
	if strings.TrimSpace(in.Name) == "" || in.PriceRegular < 0 || in.PriceVIP < 0 {
		return domain.Zone{}, fmt.Errorf("%w: nama zona dan harga", domain.ErrInvalidInput)
	}
	if in.StagePosition == "" {
		in.StagePosition = domain.StageTop
	}
	if !in.StagePosition.Valid() {
		return domain.Zone{}, fmt.Errorf("%w: posisi panggung harus TOP, BOTTOM, LEFT, RIGHT, atau NONE", domain.ErrInvalidInput)
	}
	layout := in.Layout
	if in.TemplateID != "" {
		t, err := s.repo.GetTemplate(ctx, organizerID, in.TemplateID)
		if err != nil {
			return domain.Zone{}, err
		}
		layout = t
	}
	rows, cols, seats, err := BuildSeats(layout)
	if err != nil {
		return domain.Zone{}, err
	}
	areas := StageAreas(layout.Cells)
	if len(areas) > domain.MaxStageAreas {
		return domain.Zone{}, fmt.Errorf("%w: panggung di dalam grid terpecah menjadi %d bagian, maksimal %d persegi", domain.ErrInvalidInput, len(areas), domain.MaxStageAreas)
	}
	z := domain.Zone{ID: idgen.UUID(), EventID: eventID, Name: in.Name, Type: domain.ZoneSeated,
		Rows: rows, Columns: cols, PriceRegular: in.PriceRegular, PriceVIP: in.PriceVIP,
		StagePosition: in.StagePosition, StageAreas: areas}
	err = s.tx.WithinTx(ctx, func(ctx context.Context) error {
		// Kursi diblokir ikut dihitung karena bisa dibuka lagi dan dijual.
		if err := s.checkCapacity(ctx, eventID, len(seats)); err != nil {
			return err
		}
		if err := s.repo.InsertSeatedZone(ctx, z, seats, in.TemplateID); err != nil {
			return err
		}
		if in.SaveAsTemplate != "" {
			_, err := s.repo.SaveTemplate(ctx, organizerID, in.SaveAsTemplate, rows, cols, layout)
			return err
		}
		return nil
	})
	if err == nil {
		s.eventChanged(ctx, eventID)
	}
	return z, err
}

type StandingZoneInput struct {
	Name     string `json:"name"`
	Capacity int    `json:"capacity"`
	Price    int64  `json:"price"`
}

func (s *Service) AddStandingZone(ctx context.Context, organizerID, eventID string, in StandingZoneInput) (domain.Zone, error) {
	if _, err := s.owned(ctx, organizerID, eventID); err != nil {
		return domain.Zone{}, err
	}
	if strings.TrimSpace(in.Name) == "" || in.Capacity < 1 || in.Capacity > 1_000_000 || in.Price < 0 {
		return domain.Zone{}, fmt.Errorf("%w: nama, kapasitas, atau harga", domain.ErrInvalidInput)
	}
	z := domain.Zone{ID: idgen.UUID(), EventID: eventID, Name: in.Name, Type: domain.ZoneStanding,
		Capacity: in.Capacity, Price: in.Price}
	err := s.tx.WithinTx(ctx, func(ctx context.Context) error {
		if err := s.checkCapacity(ctx, eventID, in.Capacity); err != nil {
			return err
		}
		return s.repo.InsertStandingZone(ctx, z)
	})
	if err == nil {
		s.eventChanged(ctx, eventID)
	}
	return z, err
}

// checkCapacity menjaga agar total kursi dan kuota berdiri tidak melebihi
// kapasitas izin venue. Baris event dikunci lebih dulu sehingga dua zona yang
// ditambahkan bersamaan tidak sama-sama lolos dengan sisa kapasitas yang sama.
func (s *Service) checkCapacity(ctx context.Context, eventID string, add int) error {
	limit, used, err := s.repo.LockCapacity(ctx, eventID)
	if err != nil || limit == nil {
		return err
	}
	if used+add > *limit {
		return fmt.Errorf("%w: kapasitas izin venue %d orang, sudah terpakai %d, sisa %d, sedangkan zona ini berisi %d",
			domain.ErrInvalidInput, *limit, used, max(*limit-used, 0), add)
	}
	return nil
}

// CapacityUsed menampilkan jumlah kursi dan kuota berdiri yang sudah dipakai
// event milik penyelenggara, untuk sisa kapasitas di halaman ringkasan.
func (s *Service) CapacityUsed(ctx context.Context, organizerID, eventID string) (int, error) {
	if _, err := s.owned(ctx, organizerID, eventID); err != nil {
		return 0, err
	}
	return s.repo.CapacityUsed(ctx, eventID)
}

// SetSeatBlocked: boleh dilakukan walau layout terkunci, hanya untuk kursi yang belum terjual (AS-08).
func (s *Service) SetSeatBlocked(ctx context.Context, organizerID, zoneID, seatID string, blocked bool) error {
	z, err := s.repo.GetZone(ctx, zoneID)
	if err != nil {
		return err
	}
	if _, err := s.owned(ctx, organizerID, z.EventID); err != nil {
		return err
	}
	if err := s.repo.SetSeatBlocked(ctx, zoneID, seatID, blocked); err != nil {
		return err
	}
	s.ZoneChanged(ctx, z.EventID, zoneID)
	return nil
}

func (s *Service) SubmitForReview(ctx context.Context, organizerID, eventID string) error {
	if _, err := s.owned(ctx, organizerID, eventID); err != nil {
		return err
	}
	zones, err := s.repo.ListZones(ctx, eventID)
	if err != nil {
		return err
	}
	if len(zones) == 0 {
		return fmt.Errorf("%w: event minimal punya satu zona", domain.ErrInvalidState)
	}
	return s.repo.SetEventStatus(ctx, eventID, []domain.EventStatus{domain.EventDraft}, domain.EventPendingReview, "")
}

func (s *Service) AddStaff(ctx context.Context, organizerID, eventID, staffEmail string) error {
	if _, err := s.owned(ctx, organizerID, eventID); err != nil {
		return err
	}
	return s.repo.AddStaff(ctx, eventID, strings.ToLower(strings.TrimSpace(staffEmail)))
}

// TemplateSummary adalah ringkasan template layout milik penyelenggara (FR-05).
type TemplateSummary struct {
	ID        string    `json:"id"`
	Name      string    `json:"name"`
	Rows      int       `json:"rows"`
	Columns   int       `json:"columns"`
	CreatedAt time.Time `json:"createdAt"`
}

// ListTemplates menampilkan template milik penyelenggara itu sendiri saja.
func (s *Service) ListTemplates(ctx context.Context, organizerID string) ([]TemplateSummary, error) {
	return s.repo.ListTemplates(ctx, organizerID)
}

func (s *Service) Stats(ctx context.Context, organizerID, eventID string) ([]ZoneStats, error) {
	if _, err := s.owned(ctx, organizerID, eventID); err != nil {
		return nil, err
	}
	return s.repo.Stats(ctx, eventID)
}

// ---------- Timer sistem ----------

// FinishDue menandai event tayang yang start_at-nya sudah lewat lebih dari
// after sebagai Selesai (PRD pertanyaan terbuka 4, diputuskan otomatis).
// Event Selesai tidak lagi tampil di katalog, tidak bisa dibeli, dan hilang
// dari daftar event petugas check-in. Cache event dihapus setelah UPDATE
// selesai, bukan di dalam transaksi.
func (s *Service) FinishDue(ctx context.Context, after time.Duration, limit int) (int, error) {
	if after <= 0 || limit <= 0 {
		return 0, fmt.Errorf("%w: batas waktu dan jumlah harus positif", domain.ErrInvalidInput)
	}
	ids, err := s.repo.FinishStartedBefore(ctx, s.now().Add(-after), limit)
	if err != nil {
		return 0, err
	}
	for _, id := range ids {
		s.eventChanged(ctx, id)
	}
	return len(ids), nil
}

// ---------- Admin (FR-02) ----------

func (s *Service) Review(ctx context.Context, adminID, eventID string, approve bool) error {
	to := domain.EventDraft
	if approve {
		to = domain.EventPublished
	}
	err := s.tx.WithinTx(ctx, func(ctx context.Context) error {
		if err := s.repo.SetEventStatus(ctx, eventID, []domain.EventStatus{domain.EventPendingReview}, to, adminID); err != nil {
			return err
		}
		return s.repo.Audit(ctx, adminID, "event.review", eventID, map[string]any{"approve": approve})
	})
	if err != nil {
		return err
	}
	// Penanda "tidak ditemukan" untuk event dan peta kursinya dihapus agar
	// event yang baru tayang langsung terlihat. Dipanggil setelah commit.
	var zoneIDs []string
	if zones, zerr := s.repo.ListZones(ctx, eventID); zerr == nil {
		for _, z := range zones {
			zoneIDs = append(zoneIDs, z.ID)
		}
	}
	s.eventChanged(ctx, eventID, zoneIDs...)
	return nil
}
