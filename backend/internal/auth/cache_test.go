package auth

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"ztix/internal/cache"
	"ztix/internal/domain"
)

// Session dari cache: tidak memuat hash password, kedaluwarsa tetap dicek dari
// nilai session, dan logout serta ForgetUser langsung mencabutnya walau
// database dan cache sempat berbeda.
func TestSessionCacheRevocation(t *testing.T) {
	ctx := context.Background()
	repo := newTestAuthRepository()
	u := domain.User{ID: "u1", Email: "u1@contoh.id", Role: domain.RoleCheckInStaff, PasswordHash: "pbkdf2-sha256$rahasia", GoogleSubject: "g-1"}
	repo.usersByID[u.ID] = u
	mem := cache.NewMemory()
	s := NewService(repo, time.Hour)
	s.UseCache(cache.New(mem, nil))
	now := time.Date(2026, 12, 14, 10, 0, 0, 0, time.UTC)
	s.now = func() time.Time { return now }

	sess, err := s.createSession(ctx, u)
	if err != nil {
		t.Fatal(err)
	}
	got, csrf, err := s.Authenticate(ctx, sess.Token)
	if err != nil || got.ID != "u1" || csrf != sess.CSRF {
		t.Fatalf("Authenticate: %+v %v", got, err)
	}
	if got.PasswordHash != "" || got.GoogleSubject != "" {
		t.Fatal("user dari cache tidak boleh membawa hash password atau Google subject")
	}
	key := keySession(hashToken(sess.Token))
	if !mem.Has(key) || strings.Contains(key, sess.Token) {
		t.Fatalf("session harus di-cache dengan kunci hash token, bukan token asli: %q", key)
	}

	// Hapus session langsung di database: cache masih menjawab sampai dicabut.
	delete(repo.sessions, string(hashToken(sess.Token)))
	if _, _, err := s.Authenticate(ctx, sess.Token); err != nil {
		t.Fatalf("selama belum dicabut, session dilayani dari cache: %v", err)
	}
	s.ForgetUser(ctx, "u1")
	if _, _, err := s.Authenticate(ctx, sess.Token); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("setelah ForgetUser session harus ditolak, dapat %v", err)
	}

	sess2, _ := s.createSession(ctx, u)
	if _, _, err := s.Authenticate(ctx, sess2.Token); err != nil {
		t.Fatal(err)
	}
	if err := s.Logout(ctx, sess2.Token); err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.Authenticate(ctx, sess2.Token); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("setelah logout session harus ditolak, dapat %v", err)
	}

	// Kedaluwarsa dicek dari nilai session walau entri cache masih hidup.
	sess3, _ := s.createSession(ctx, u)
	if _, _, err := s.Authenticate(ctx, sess3.Token); err != nil {
		t.Fatal(err)
	}
	now = now.Add(2 * time.Hour)
	if _, _, err := s.Authenticate(ctx, sess3.Token); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("session kedaluwarsa harus ditolak walau ada di cache, dapat %v", err)
	}
}
