// Package admin berisi antrean kerja admin platform: penyelenggara yang
// menunggu verifikasi (FR-02), event yang menunggu review (FR-02), dan order
// yang perlu refund manual (temuan T1, W-03). Aksi verifikasi dan review ada di
// paket auth/event, sedangkan penandaan refund selesai ada di paket ini.
package admin

import (
	"context"
	"fmt"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"ztix/internal/domain"
)

type OrganizerSummary struct {
	ID               string    `json:"id"`
	Name             string    `json:"name"`
	Email            string    `json:"email"`
	Phone            string    `json:"phone"`
	OrganizationName string    `json:"organizationName"`
	Verified         bool      `json:"verified"`
	CreatedAt        time.Time `json:"createdAt"`
}

type EventSummary struct {
	ID            string             `json:"id"`
	Title         string             `json:"title"`
	VenueName     string             `json:"venueName"`
	OrganizerName string             `json:"organizerName"`
	StartAt       time.Time          `json:"startAt"`
	SalesStart    time.Time          `json:"salesStart"`
	SalesEnd      time.Time          `json:"salesEnd"`
	Status        domain.EventStatus `json:"status"`
	ZoneCount     int                `json:"zoneCount"`
}

type RefundOrder struct {
	ID         string             `json:"id"`
	Code       string             `json:"code"`
	Status     domain.OrderStatus `json:"status"`
	EventTitle string             `json:"eventTitle"`
	ZoneName   string             `json:"zoneName"`
	BuyerName  string             `json:"buyerName"`
	BuyerEmail string             `json:"buyerEmail"`
	BuyerPhone string             `json:"buyerPhone"`
	Total      int64              `json:"total"`
	GatewayRef string             `json:"gatewayRef"`
	PaidAt     *time.Time         `json:"paidAt"`
	UpdatedAt  time.Time          `json:"updatedAt"`
	// Terisi setelah admin menandai refund selesai.
	RefundRef  string     `json:"refundRef"`
	RefundedAt *time.Time `json:"refundedAt"`
}

type Repository interface {
	ListOrganizers(ctx context.Context, verified bool) ([]OrganizerSummary, error)
	ListEventsByStatus(ctx context.Context, status domain.EventStatus) ([]EventSummary, error)
	ListOrdersByStatus(ctx context.Context, status domain.OrderStatus) ([]RefundOrder, error)
	// GetOrderStatusForUpdate mengunci baris order (FOR UPDATE) lalu
	// mengembalikan statusnya. Wajib dipanggil di dalam WithinTx.
	GetOrderStatusForUpdate(ctx context.Context, orderID string) (domain.OrderStatus, error)
	// MarkOrderRefunded memakai UPDATE bersyarat dari NEEDS_REFUND dan
	// mengembalikan false bila tidak ada baris yang berubah.
	MarkOrderRefunded(ctx context.Context, orderID, ref string, at time.Time) (bool, error)
	Audit(ctx context.Context, actorID, action, target string, detail map[string]any) error
}

type TxRunner interface {
	WithinTx(ctx context.Context, fn func(ctx context.Context) error) error
}

type Service struct {
	repo Repository
	tx   TxRunner
	now  func() time.Time
}

func NewService(r Repository, tx TxRunner) *Service {
	return &Service{repo: r, tx: tx, now: time.Now}
}

func (s *Service) Organizers(ctx context.Context, verified bool) ([]OrganizerSummary, error) {
	return s.repo.ListOrganizers(ctx, verified)
}

func (s *Service) Events(ctx context.Context, status domain.EventStatus) ([]EventSummary, error) {
	switch status {
	case domain.EventDraft, domain.EventPendingReview, domain.EventPublished, domain.EventFinished:
		return s.repo.ListEventsByStatus(ctx, status)
	}
	return nil, fmt.Errorf("%w: status event", domain.ErrInvalidInput)
}

// Orders sengaja hanya melayani NEEDS_REFUND dan REFUNDED. Daftar order lain
// berisi data pribadi pembeli dan tidak dibutuhkan admin.
func (s *Service) Orders(ctx context.Context, status domain.OrderStatus) ([]RefundOrder, error) {
	if status != domain.OrderNeedsRefund && status != domain.OrderRefunded {
		return nil, fmt.Errorf("%w: hanya status NEEDS_REFUND dan REFUNDED yang tersedia", domain.ErrInvalidInput)
	}
	return s.repo.ListOrdersByStatus(ctx, status)
}

// MarkRefunded = UC-16 langkah 4 (T1, W-03). Admin mengembalikan dana lewat
// dashboard Xendit di luar sistem, lalu mencatat nomor referensinya di sini.
// Tidak ada uang yang bergerak lewat endpoint ini.
//
// Idempoten: order yang sudah REFUNDED tidak diubah lagi, sehingga klik ganda
// tidak menimpa referensi pertama. Order dengan status lain ditolak.
func (s *Service) MarkRefunded(ctx context.Context, adminID, orderID, reference string) error {
	ref, err := cleanRef(reference)
	if err != nil {
		return err
	}
	return s.tx.WithinTx(ctx, func(ctx context.Context) error {
		st, err := s.repo.GetOrderStatusForUpdate(ctx, orderID)
		if err != nil {
			return err
		}
		switch st {
		case domain.OrderRefunded:
			return nil
		case domain.OrderNeedsRefund:
		default:
			return fmt.Errorf("%w: hanya order Perlu Refund yang bisa ditandai sudah direfund", domain.ErrInvalidState)
		}
		ok, err := s.repo.MarkOrderRefunded(ctx, orderID, ref, s.now())
		if err != nil {
			return err
		}
		if !ok {
			return domain.ErrInvalidState
		}
		return s.repo.Audit(ctx, adminID, "order.refunded", orderID, map[string]any{"refundRef": ref})
	})
}

// cleanRef: referensi refund dari dashboard Xendit, misalnya rfd-xxx. Wajib
// 3-100 karakter tanpa karakter kontrol agar aman ditampilkan dan diekspor.
func cleanRef(s string) (string, error) {
	s = strings.TrimSpace(s)
	n := utf8.RuneCountInString(s)
	if n < 3 || n > 100 || !utf8.ValidString(s) {
		return "", fmt.Errorf("%w: nomor referensi refund wajib diisi (3-100 karakter)", domain.ErrInvalidInput)
	}
	for _, r := range s {
		if unicode.IsControl(r) {
			return "", fmt.Errorf("%w: nomor referensi refund berisi karakter tidak sah", domain.ErrInvalidInput)
		}
	}
	return s, nil
}
