// Package staff mengelola petugas check-in sebuah event (UC-13, US-08): akun
// yang dibuat Event Partner, daftar petugas beserta jumlah pindaiannya,
// pencabutan akses, dan daftar event untuk petugas yang sedang login.
//
// Menugaskan akun petugas yang sudah ada (berdasarkan email) tetap di paket
// event (Service.AddStaff), karena sudah dipakai sejak rilis pertama.
package staff

import (
	"context"
	"fmt"
	"net/mail"
	"strings"
	"time"

	"ztix/internal/auth"
	"ztix/internal/domain"
	"ztix/internal/idgen"
)

// Member adalah satu petugas yang ditugaskan ke event.
type Member struct {
	ID         string     `json:"id"`
	Name       string     `json:"name"`
	Email      string     `json:"email"`
	AssignedAt time.Time  `json:"assignedAt"`
	ScanCount  int        `json:"scanCount"`
	LastScanAt *time.Time `json:"lastScanAt"`
}

// AccountInput sengaja tidak punya field role. Role selalu CHECKIN_STAFF dan
// ditentukan server; body yang memuat field role ditolak oleh decoder karena
// field tidak dikenal.
type AccountInput struct {
	Name     string `json:"name"`
	Email    string `json:"email"`
	Password string `json:"password"`
}

// AssignedEvent adalah event yang terlihat oleh petugas di halaman pemindai.
type AssignedEvent struct {
	ID        string             `json:"id"`
	Title     string             `json:"title"`
	VenueName string             `json:"venueName"`
	StartAt   time.Time          `json:"startAt"`
	Status    domain.EventStatus `json:"-"`
}

type Repository interface {
	EventOrganizer(ctx context.Context, eventID string) (string, error)
	ListMembers(ctx context.Context, eventID string) ([]Member, error)
	GetMember(ctx context.Context, eventID, userID string) (Member, error)
	// CreateStaffUser menyimpan akun CHECKIN_STAFF. Email terdaftar -> ErrEmailTaken.
	CreateStaffUser(ctx context.Context, u domain.User, createdBy string) error
	Assign(ctx context.Context, eventID, userID, assignedBy string) error
	// Unassign menghapus penugasan. Tidak ada penugasan -> ErrNotFound.
	Unassign(ctx context.Context, eventID, userID string) error
	CountAssignments(ctx context.Context, userID string) (int, error)
	DeleteUserSessions(ctx context.Context, userID string) error
	ListAssignedEvents(ctx context.Context, userID string) ([]AssignedEvent, error)
	Audit(ctx context.Context, actorID, action, target string, detail map[string]any) error
}

type TxRunner interface {
	WithinTx(ctx context.Context, fn func(ctx context.Context) error) error
}

type Service struct {
	repo Repository
	tx   TxRunner
	hash func(string) (string, error)
}

func NewService(r Repository, tx TxRunner) *Service {
	return &Service{repo: r, tx: tx, hash: auth.HashPassword}
}

func (s *Service) owned(ctx context.Context, organizerID, eventID string) error {
	owner, err := s.repo.EventOrganizer(ctx, eventID)
	if err != nil {
		return err
	}
	if owner != organizerID {
		return domain.ErrNotFound // data milik orang lain dijawab 404
	}
	return nil
}

// List menampilkan petugas event beserta jumlah pindaian di event itu saja.
func (s *Service) List(ctx context.Context, organizerID, eventID string) ([]Member, error) {
	if err := s.owned(ctx, organizerID, eventID); err != nil {
		return nil, err
	}
	out, err := s.repo.ListMembers(ctx, eventID)
	if out == nil && err == nil {
		out = []Member{}
	}
	return out, err
}

// CreateAccount membuat akun CHECKIN_STAFF lalu langsung menugaskannya ke
// event. Akun, penugasan, dan audit log disimpan dalam satu transaksi.
func (s *Service) CreateAccount(ctx context.Context, organizerID, eventID string, in AccountInput) (Member, error) {
	if err := s.owned(ctx, organizerID, eventID); err != nil {
		return Member{}, err
	}
	in.Name = strings.TrimSpace(in.Name)
	in.Email = strings.ToLower(strings.TrimSpace(in.Email))
	if in.Name == "" || len(in.Name) > 100 {
		return Member{}, fmt.Errorf("%w: nama petugas 1 sampai 100 karakter", domain.ErrInvalidInput)
	}
	if a, err := mail.ParseAddress(in.Email); err != nil || a.Address != in.Email {
		return Member{}, fmt.Errorf("%w: email", domain.ErrInvalidInput)
	}
	if err := auth.ValidatePassword(in.Password); err != nil {
		return Member{}, err
	}
	hash, err := s.hash(in.Password)
	if err != nil {
		return Member{}, err
	}
	u := domain.User{ID: idgen.UUID(), Name: in.Name, Email: in.Email,
		Role: domain.RoleCheckInStaff, PasswordHash: hash, Verified: true}
	var m Member
	err = s.tx.WithinTx(ctx, func(ctx context.Context) error {
		if err := s.repo.CreateStaffUser(ctx, u, organizerID); err != nil {
			return err
		}
		if err := s.repo.Assign(ctx, eventID, u.ID, organizerID); err != nil {
			return err
		}
		// Hanya ID yang dicatat; password dan hash tidak pernah masuk log.
		if err := s.repo.Audit(ctx, organizerID, "staff.create", u.ID, map[string]any{"eventId": eventID}); err != nil {
			return err
		}
		var err error
		m, err = s.repo.GetMember(ctx, eventID, u.ID)
		return err
	})
	if err != nil {
		return Member{}, err
	}
	return m, nil
}

// Remove mencabut penugasan petugas dari event. Akun dan riwayat pindaiannya
// tetap ada. Bila petugas tidak lagi ditugaskan di event mana pun, semua
// session-nya dihapus agar perangkat di pintu masuk tidak bisa dipakai lagi.
func (s *Service) Remove(ctx context.Context, organizerID, eventID, userID string) error {
	if err := s.owned(ctx, organizerID, eventID); err != nil {
		return err
	}
	return s.tx.WithinTx(ctx, func(ctx context.Context) error {
		if err := s.repo.Unassign(ctx, eventID, userID); err != nil {
			return err
		}
		left, err := s.repo.CountAssignments(ctx, userID)
		if err != nil {
			return err
		}
		if left == 0 {
			if err := s.repo.DeleteUserSessions(ctx, userID); err != nil {
				return err
			}
		}
		return s.repo.Audit(ctx, organizerID, "staff.remove", userID, map[string]any{"eventId": eventID})
	})
}

// AssignedEvents: event tayang tempat petugas ditugaskan. Event draft atau
// yang sudah selesai tidak ditampilkan karena tiketnya belum atau tidak lagi
// dipindai.
func (s *Service) AssignedEvents(ctx context.Context, staffID string) ([]AssignedEvent, error) {
	all, err := s.repo.ListAssignedEvents(ctx, staffID)
	if err != nil {
		return nil, err
	}
	out := make([]AssignedEvent, 0, len(all))
	for _, e := range all {
		if e.Status == domain.EventPublished {
			out = append(out, e)
		}
	}
	return out, nil
}
