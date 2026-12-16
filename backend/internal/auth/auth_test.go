package auth

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"ztix/internal/domain"
)

func TestHashAndVerifyPassword(t *testing.T) {
	h, err := HashPassword("rahasia-panjang-123")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(h, "pbkdf2-sha256$600000$") {
		t.Fatalf("format hash: %s", h)
	}
	if !VerifyPassword("rahasia-panjang-123", h) {
		t.Fatal("password benar harus lolos")
	}
	if VerifyPassword("rahasia-panjang-124", h) {
		t.Fatal("password salah harus ditolak")
	}
	h2, _ := HashPassword("rahasia-panjang-123")
	if h == h2 {
		t.Fatal("salt harus acak sehingga hash berbeda")
	}
}

func TestVerifyRejectsWeakOrMalformed(t *testing.T) {
	for _, enc := range []string{"", "md5$x$y$z", "pbkdf2-sha256$1000$AAAA$AAAA"} {
		if VerifyPassword("x", enc) {
			t.Fatalf("%q harus ditolak", enc)
		}
	}
}

func TestValidatePassword(t *testing.T) {
	if ValidatePassword("pendek") == nil {
		t.Fatal("password < 10 karakter harus ditolak")
	}
	if ValidatePassword("cukup-panjang") != nil {
		t.Fatal("password valid ditolak")
	}
}

type testAuthRepository struct {
	usersByID      map[string]domain.User
	usersByEmail   map[string]domain.User
	usersBySubject map[string]domain.User
	sessions       map[string]testSession
}

type testSession struct {
	userID  string
	csrf    string
	expires time.Time
}

func newTestAuthRepository() *testAuthRepository {
	return &testAuthRepository{
		usersByID: make(map[string]domain.User), usersByEmail: make(map[string]domain.User),
		usersBySubject: make(map[string]domain.User), sessions: make(map[string]testSession),
	}
}

func (r *testAuthRepository) CreateUser(_ context.Context, user domain.User) error {
	if _, exists := r.usersByEmail[user.Email]; exists {
		return domain.ErrEmailTaken
	}
	r.usersByID[user.ID] = user
	r.usersByEmail[user.Email] = user
	if user.GoogleSubject != "" {
		r.usersBySubject[user.GoogleSubject] = user
	}
	return nil
}

func (r *testAuthRepository) GetUserByEmail(_ context.Context, email string) (domain.User, error) {
	user, ok := r.usersByEmail[email]
	if !ok {
		return domain.User{}, domain.ErrNotFound
	}
	return user, nil
}

func (r *testAuthRepository) GetUserByGoogleSubject(_ context.Context, subject string) (domain.User, error) {
	user, ok := r.usersBySubject[subject]
	if !ok {
		return domain.User{}, domain.ErrNotFound
	}
	return user, nil
}

func (r *testAuthRepository) SetGoogleSubject(_ context.Context, userID, subject string) error {
	user, ok := r.usersByID[userID]
	if !ok || user.Role != domain.RoleBuyer {
		return domain.ErrEmailTaken
	}
	if _, exists := r.usersBySubject[subject]; exists {
		return domain.ErrEmailTaken
	}
	user.GoogleSubject = subject
	r.usersByID[userID] = user
	r.usersByEmail[user.Email] = user
	r.usersBySubject[subject] = user
	return nil
}

func (r *testAuthRepository) GetUserByID(_ context.Context, id string) (domain.User, error) {
	user, ok := r.usersByID[id]
	if !ok {
		return domain.User{}, domain.ErrNotFound
	}
	return user, nil
}

func (r *testAuthRepository) CreateSession(_ context.Context, tokenHash []byte, userID, csrf string, expires time.Time) error {
	r.sessions[string(tokenHash)] = testSession{userID: userID, csrf: csrf, expires: expires}
	return nil
}

func (r *testAuthRepository) GetSession(_ context.Context, tokenHash []byte) (string, string, time.Time, error) {
	session, ok := r.sessions[string(tokenHash)]
	if !ok {
		return "", "", time.Time{}, domain.ErrNotFound
	}
	return session.userID, session.csrf, session.expires, nil
}

func (r *testAuthRepository) DeleteSession(_ context.Context, tokenHash []byte) error {
	delete(r.sessions, string(tokenHash))
	return nil
}

func TestLoginWithGoogleRequiresRegistrationConsentAndCreatesBuyerSession(t *testing.T) {
	repo := newTestAuthRepository()
	service := NewService(repo, time.Hour)

	if _, err := service.LoginWithGoogle(context.Background(), "google-subject", "buyer@example.com", "Buyer", false); !errors.Is(err, domain.ErrInvalidCredentials) {
		t.Fatalf("login tanpa akun harus gagal, got %v", err)
	}
	session, err := service.LoginWithGoogle(context.Background(), "google-subject", "Buyer@Example.com", "Buyer", true)
	if err != nil {
		t.Fatal(err)
	}
	if session.User.Role != domain.RoleBuyer || !session.User.Verified ||
		session.User.Email != "buyer@example.com" || session.User.GoogleSubject != "google-subject" {
		t.Fatalf("akun Google yang dibuat tidak sesuai: %+v", session.User)
	}
	if len(repo.sessions) != 1 || session.Token == "" || session.CSRF == "" {
		t.Fatal("login Google harus membuat session dan token CSRF")
	}
}

func TestLoginWithGoogleRejectsOrganizerIdentity(t *testing.T) {
	repo := newTestAuthRepository()
	user := domain.User{
		ID: "organizer-id", Name: "Organizer", Email: "partner@example.com",
		Role: domain.RoleOrganizer, GoogleSubject: "partner-google-subject",
	}
	if err := repo.CreateUser(context.Background(), user); err != nil {
		t.Fatal(err)
	}
	service := NewService(repo, time.Hour)
	if _, err := service.LoginWithGoogle(context.Background(), user.GoogleSubject, user.Email, user.Name, true); !errors.Is(err, domain.ErrInvalidCredentials) {
		t.Fatalf("akun penyelenggara tidak boleh login dengan Google, got %v", err)
	}
}
