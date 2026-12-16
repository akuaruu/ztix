// Package ticket berisi TicketService (SEQ-28, SEQ-29) dan layanan check-in (UC-13).
package ticket

import (
	"context"
	"errors"
	"fmt"
	"time"

	"ztix/internal/domain"
	"ztix/internal/idgen"
)

type Repository interface {
	SaveAll(ctx context.Context, tickets []domain.Ticket) error
	ListByBuyer(ctx context.Context, buyerID string) ([]domain.Ticket, error)
	// SeatLabels mengembalikan label kursi (mis. "A5") per seat id dan nama zona order.
	OrderLabels(ctx context.Context, o domain.Order) (zoneName string, seatLabels map[string]string, err error)
}

type Service struct {
	repo Repository
	now  func() time.Time
}

func NewService(repo Repository) *Service { return &Service{repo: repo, now: time.Now} }

// QRTokenBytes = 32 byte (256 bit). NFR-04 meminta minimal 128 bit.
const QRTokenBytes = 32

// generateQrToken = SEQ-29.
func generateQrToken() string { return idgen.Token(QRTokenBytes) }

// IssueTickets = SEQ-28. Satu tiket untuk setiap OrderItem (fragment loop).
// Dipanggil di dalam transaksi MarkPaid.
func (s *Service) IssueTickets(ctx context.Context, o domain.Order) ([]domain.Ticket, error) {
	zoneName, labels, err := s.repo.OrderLabels(ctx, o)
	if err != nil {
		return nil, err
	}
	now := s.now()
	out := make([]domain.Ticket, 0, len(o.Items))
	for _, it := range o.Items {
		out = append(out, domain.Ticket{
			ID: idgen.UUID(), OrderItemID: it.ID, OrderID: o.ID, EventID: o.EventID,
			ZoneName: zoneName, SeatLabel: labels[it.SeatID], QRToken: generateQrToken(),
			Status: domain.TicketActive, IssuedAt: now,
		})
	}
	if err := s.repo.SaveAll(ctx, out); err != nil {
		return nil, fmt.Errorf("simpan tiket: %w", err)
	}
	return out, nil
}

func (s *Service) ListByBuyer(ctx context.Context, buyerID string) ([]domain.Ticket, error) {
	return s.repo.ListByBuyer(ctx, buyerID)
}

// ---------- Check-in (UC-13, FR-14) ----------

type CheckInRepository interface {
	IsStaffOfEvent(ctx context.Context, staffID, eventID string) (bool, error)
	// UseTicket menandai tiket USED secara atomik bila masih ACTIVE dan milik eventID.
	UseTicket(ctx context.Context, token, eventID, staffID string) (domain.Ticket, error)
	FindByToken(ctx context.Context, token string) (domain.Ticket, error)
	// LogScan mencatat satu pindaian untuk monitoring Event Partner (US-08).
	LogScan(ctx context.Context, s ScanLog) error
}

// ScanLog sengaja tidak memuat token QR. TicketID kosong untuk NOT_FOUND dan
// WRONG_EVENT, agar tiket event lain tidak terlihat oleh penyelenggara event ini.
type ScanLog struct {
	EventID  string
	TicketID string
	StaffID  string
	Outcome  string // VALID | ALREADY_USED | WRONG_EVENT | NOT_FOUND
}

type TxRunner interface {
	WithinTx(ctx context.Context, fn func(ctx context.Context) error) error
}

type CheckInService struct {
	repo CheckInRepository
	tx   TxRunner
}

func NewCheckInService(r CheckInRepository, tx TxRunner) *CheckInService {
	return &CheckInService{repo: r, tx: tx}
}

const (
	OutcomeValid       = "VALID"
	OutcomeAlreadyUsed = "ALREADY_USED"
	OutcomeWrongEvent  = "WRONG_EVENT"
	OutcomeNotFound    = "NOT_FOUND"
)

type CheckInResult struct {
	Valid       bool       `json:"valid"`
	Reason      string     `json:"reason,omitempty"` // NOT_FOUND | ALREADY_USED | WRONG_EVENT
	ZoneName    string     `json:"zoneName,omitempty"`
	SeatLabel   string     `json:"seatLabel,omitempty"`
	CheckedInAt *time.Time `json:"checkedInAt,omitempty"`
}

// CheckIn memvalidasi QR dan mencatat hasilnya. Update tiket dan log pindaian
// berada di satu transaksi, sehingga jumlah check-in di monitoring selalu sama
// dengan jumlah tiket USED. Petugas yang tidak ditugaskan ditolak tanpa log.
func (c *CheckInService) CheckIn(ctx context.Context, staffID, eventID, token string) (CheckInResult, error) {
	ok, err := c.repo.IsStaffOfEvent(ctx, staffID, eventID)
	if err != nil {
		return CheckInResult{}, err
	}
	if !ok {
		return CheckInResult{}, domain.ErrForbidden
	}
	var res CheckInResult
	err = c.tx.WithinTx(ctx, func(ctx context.Context) error {
		var ticketID string
		var err error
		res, ticketID, err = c.evaluate(ctx, staffID, eventID, token)
		if err != nil {
			return err
		}
		outcome := res.Reason
		if res.Valid {
			outcome = OutcomeValid
		}
		return c.repo.LogScan(ctx, ScanLog{EventID: eventID, TicketID: ticketID, StaffID: staffID, Outcome: outcome})
	})
	if err != nil {
		return CheckInResult{}, err
	}
	return res, nil
}

// evaluate mengembalikan hasil scan dan ID tiket yang boleh dicatat di log.
func (c *CheckInService) evaluate(ctx context.Context, staffID, eventID, token string) (CheckInResult, string, error) {
	t, err := c.repo.UseTicket(ctx, token, eventID, staffID)
	if err == nil {
		return CheckInResult{Valid: true, ZoneName: t.ZoneName, SeatLabel: t.SeatLabel, CheckedInAt: t.CheckedInAt}, t.ID, nil
	}
	if !errors.Is(err, domain.ErrNotFound) {
		return CheckInResult{}, "", err
	}
	// UseTicket gagal: cari tahu alasannya untuk ditampilkan ke petugas.
	t, err = c.repo.FindByToken(ctx, token)
	switch {
	case errors.Is(err, domain.ErrNotFound):
		return CheckInResult{Valid: false, Reason: OutcomeNotFound}, "", nil // E1
	case err != nil:
		return CheckInResult{}, "", err
	case t.EventID != eventID:
		return CheckInResult{Valid: false, Reason: OutcomeWrongEvent}, "", nil // E3
	default:
		return CheckInResult{Valid: false, Reason: OutcomeAlreadyUsed, CheckedInAt: t.CheckedInAt}, t.ID, nil // E2, AC-04
	}
}
