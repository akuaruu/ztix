// Package auth: registrasi, login, dan session (FR-01).
//
// Password di-hash dengan PBKDF2-HMAC-SHA256 600.000 iterasi (crypto/pbkdf2,
// standard library Go 1.24). Session disimpan di server; cookie hanya membawa
// token acak, dan database hanya menyimpan hash SHA-256 dari token itu.
package auth

import (
	"context"
	"crypto/pbkdf2"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"fmt"
	"net/mail"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"ztix/internal/domain"
	"ztix/internal/idgen"
)

const (
	pbkdf2Iter  = 600_000
	saltBytes   = 16
	keyBytes    = 32
	minPassword = 10
	maxPassword = 128
)

func HashPassword(pw string) (string, error) {
	salt := make([]byte, saltBytes)
	if _, err := rand.Read(salt); err != nil {
		return "", err
	}
	key, err := pbkdf2.Key(sha256.New, pw, salt, pbkdf2Iter, keyBytes)
	if err != nil {
		return "", err
	}
	enc := base64.RawStdEncoding
	return fmt.Sprintf("pbkdf2-sha256$%d$%s$%s", pbkdf2Iter, enc.EncodeToString(salt), enc.EncodeToString(key)), nil
}

func VerifyPassword(pw, encoded string) bool {
	parts := strings.Split(encoded, "$")
	if len(parts) != 4 || parts[0] != "pbkdf2-sha256" {
		return false
	}
	iter, err := strconv.Atoi(parts[1])
	if err != nil || iter < 100_000 {
		return false
	}
	enc := base64.RawStdEncoding
	salt, err1 := enc.DecodeString(parts[2])
	want, err2 := enc.DecodeString(parts[3])
	if err1 != nil || err2 != nil {
		return false
	}
	got, err := pbkdf2.Key(sha256.New, pw, salt, iter, len(want))
	if err != nil {
		return false
	}
	return subtle.ConstantTimeCompare(got, want) == 1
}

// dummyHash dipakai saat email tidak ditemukan agar waktu respons login sama
// (mencegah enumerasi akun lewat timing).
var dummyHash, _ = HashPassword("ztix-dummy-password-for-timing")

func ValidatePassword(pw string) error {
	n := utf8.RuneCountInString(pw)
	if n < minPassword || n > maxPassword {
		return fmt.Errorf("%w: password %d sampai %d karakter", domain.ErrInvalidInput, minPassword, maxPassword)
	}
	return nil
}

type Repository interface {
	CreateUser(ctx context.Context, u domain.User) error
	GetUserByEmail(ctx context.Context, email string) (domain.User, error)
	GetUserByGoogleSubject(ctx context.Context, subject string) (domain.User, error)
	SetGoogleSubject(ctx context.Context, userID, subject string) error
	GetUserByID(ctx context.Context, id string) (domain.User, error)
	CreateSession(ctx context.Context, tokenHash []byte, userID, csrf string, expires time.Time) error
	GetSession(ctx context.Context, tokenHash []byte) (userID, csrf string, expires time.Time, err error)
	DeleteSession(ctx context.Context, tokenHash []byte) error
}

type Service struct {
	repo  Repository
	ttl   time.Duration
	now   func() time.Time
	cache Cache
}

func NewService(r Repository, ttl time.Duration) *Service {
	return &Service{repo: r, ttl: ttl, now: time.Now, cache: noCache{}}
}

type RegisterInput struct {
	Name     string      `json:"name"`
	Email    string      `json:"email"`
	Phone    string      `json:"phone"`
	Password string      `json:"password"`
	Role     domain.Role `json:"role"`
}

func (s *Service) Register(ctx context.Context, in RegisterInput) (domain.User, error) {
	in.Email = strings.ToLower(strings.TrimSpace(in.Email))
	if _, err := mail.ParseAddress(in.Email); err != nil {
		return domain.User{}, fmt.Errorf("%w: email", domain.ErrInvalidInput)
	}
	if strings.TrimSpace(in.Name) == "" || len(in.Name) > 100 {
		return domain.User{}, fmt.Errorf("%w: nama", domain.ErrInvalidInput)
	}
	if err := ValidatePassword(in.Password); err != nil {
		return domain.User{}, err
	}
	if in.Role == "" {
		in.Role = domain.RoleBuyer
	}
	if in.Role != domain.RoleBuyer && in.Role != domain.RoleOrganizer {
		return domain.User{}, fmt.Errorf("%w: role", domain.ErrInvalidInput) // ADMIN/STAFF dibuat oleh admin
	}
	hash, err := HashPassword(in.Password)
	if err != nil {
		return domain.User{}, err
	}
	u := domain.User{ID: idgen.UUID(), Name: in.Name, Email: in.Email, Phone: in.Phone, Role: in.Role, PasswordHash: hash}
	if err := s.repo.CreateUser(ctx, u); err != nil {
		return domain.User{}, err
	}
	return u, nil
}

type Session struct {
	Token     string // hanya dikirim ke browser lewat cookie, tidak disimpan
	CSRF      string
	ExpiresAt time.Time
	User      domain.User
}

func hashToken(t string) []byte { h := sha256.Sum256([]byte(t)); return h[:] }

func (s *Service) Login(ctx context.Context, email, pw string) (Session, error) {
	u, err := s.repo.GetUserByEmail(ctx, strings.ToLower(strings.TrimSpace(email)))
	if err != nil {
		VerifyPassword(pw, dummyHash)
		if errors.Is(err, domain.ErrNotFound) {
			return Session{}, domain.ErrInvalidCredentials
		}
		return Session{}, err
	}
	if !VerifyPassword(pw, u.PasswordHash) {
		return Session{}, domain.ErrInvalidCredentials
	}
	return s.createSession(ctx, u)
}

func (s *Service) LoginWithGoogle(ctx context.Context, subject, email, name string, allowRegistration bool) (Session, error) {
	subject = strings.TrimSpace(subject)
	email = strings.ToLower(strings.TrimSpace(email))
	if subject == "" {
		return Session{}, domain.ErrInvalidCredentials
	}
	if _, err := mail.ParseAddress(email); err != nil {
		return Session{}, domain.ErrInvalidCredentials
	}
	name = strings.TrimSpace(name)
	if name == "" {
		name = strings.SplitN(email, "@", 2)[0]
	}
	if len(name) > 100 {
		name = string([]rune(name)[:100])
	}

	u, err := s.repo.GetUserByGoogleSubject(ctx, subject)
	if err == nil {
		if u.Role != domain.RoleBuyer {
			return Session{}, domain.ErrInvalidCredentials
		}
		return s.createSession(ctx, u)
	}
	if !errors.Is(err, domain.ErrNotFound) {
		return Session{}, err
	}

	u, err = s.repo.GetUserByEmail(ctx, email)
	if err == nil {
		if u.Role != domain.RoleBuyer || (u.GoogleSubject != "" && u.GoogleSubject != subject) {
			return Session{}, domain.ErrInvalidCredentials
		}
		if u.GoogleSubject == "" {
			if err := s.repo.SetGoogleSubject(ctx, u.ID, subject); err != nil {
				u, err = s.repo.GetUserByGoogleSubject(ctx, subject)
				if err != nil || u.Role != domain.RoleBuyer {
					return Session{}, domain.ErrInvalidCredentials
				}
			} else {
				u.GoogleSubject = subject
			}
		}
		return s.createSession(ctx, u)
	}
	if !errors.Is(err, domain.ErrNotFound) || !allowRegistration {
		return Session{}, domain.ErrInvalidCredentials
	}

	randomPassword := idgen.Token(32)
	passwordHash, err := HashPassword(randomPassword)
	if err != nil {
		return Session{}, err
	}
	u = domain.User{
		ID: idgen.UUID(), Name: name, Email: email, Role: domain.RoleBuyer,
		PasswordHash: passwordHash, GoogleSubject: subject, Verified: true,
	}
	if err := s.repo.CreateUser(ctx, u); err != nil {
		u, lookupErr := s.repo.GetUserByGoogleSubject(ctx, subject)
		if lookupErr == nil && u.Role == domain.RoleBuyer {
			return s.createSession(ctx, u)
		}
		return Session{}, err
	}
	return s.createSession(ctx, u)
}

func (s *Service) createSession(ctx context.Context, u domain.User) (Session, error) {
	sess := Session{Token: idgen.Token(32), CSRF: idgen.Token(32), ExpiresAt: s.now().Add(s.ttl), User: u}
	if err := s.repo.CreateSession(ctx, hashToken(sess.Token), u.ID, sess.CSRF, sess.ExpiresAt); err != nil {
		return Session{}, err
	}
	return sess, nil
}

func (s *Service) Authenticate(ctx context.Context, token string) (domain.User, string, error) {
	if token == "" {
		return domain.User{}, "", domain.ErrNotFound
	}
	h := hashToken(token)
	cs, err := s.lookupSession(ctx, h)
	if err != nil {
		return domain.User{}, "", err
	}
	// Masa berlaku selalu dicek dari nilai session, bukan dari TTL cache.
	if !s.now().Before(cs.Expires) {
		_ = s.repo.DeleteSession(ctx, h)
		s.cache.Invalidate(ctx, keySession(h))
		return domain.User{}, "", domain.ErrNotFound
	}
	return cs.User, cs.CSRF, nil
}

// Logout menghapus session di database lalu cache-nya, sehingga cookie lama
// langsung ditolak di semua instance.
func (s *Service) Logout(ctx context.Context, token string) error {
	h := hashToken(token)
	if err := s.repo.DeleteSession(ctx, h); err != nil {
		return err
	}
	s.cache.Invalidate(ctx, keySession(h))
	return nil
}
