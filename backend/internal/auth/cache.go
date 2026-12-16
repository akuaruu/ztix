package auth

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"time"

	"ztix/internal/domain"
)

// Cache menyimpan hasil pencarian session agar setiap request yang membawa
// cookie tidak selalu menjalankan dua query (session dan user). Diimplementasikan
// cache.Cache di atas Redis.
type Cache interface {
	Fetch(ctx context.Context, key string, ttl time.Duration, load func(context.Context) ([]byte, error)) ([]byte, error)
	Invalidate(ctx context.Context, keys ...string)
	Track(ctx context.Context, set, key string, ttl time.Duration)
	InvalidateSet(ctx context.Context, set string)
}

// ttlSession membatasi berapa lama perubahan pada akun (misalnya verifikasi
// penyelenggara) bisa tertunda bila invalidasi gagal. Logout, pencabutan
// petugas, dan verifikasi menghapus cache-nya langsung.
const ttlSession = 30 * time.Second

// Kunci memakai hash token (sama dengan kolom sessions.token_hash), bukan
// token aslinya, sehingga isi Redis tidak bisa dipakai sebagai cookie.
func keySession(tokenHash []byte) string { return "session:" + hex.EncodeToString(tokenHash) }
func keyUserSessions(userID string) string {
	return "user-sessions:" + userID
}

// cachedSession tidak memuat hash password dan Google subject.
type cachedSession struct {
	User    domain.User
	CSRF    string
	Expires time.Time
}

type noCache struct{}

func (noCache) Fetch(ctx context.Context, _ string, _ time.Duration, load func(context.Context) ([]byte, error)) ([]byte, error) {
	return load(ctx)
}
func (noCache) Invalidate(context.Context, ...string)                {}
func (noCache) Track(context.Context, string, string, time.Duration) {}
func (noCache) InvalidateSet(context.Context, string)                {}

// UseCache memasang cache session.
func (s *Service) UseCache(c Cache) {
	if c != nil {
		s.cache = c
	}
}

func (s *Service) lookupSession(ctx context.Context, tokenHash []byte) (cachedSession, error) {
	key := keySession(tokenHash)
	b, err := s.cache.Fetch(ctx, key, ttlSession, func(ctx context.Context) ([]byte, error) {
		uid, csrf, exp, err := s.repo.GetSession(ctx, tokenHash)
		if err != nil {
			return nil, err
		}
		u, err := s.repo.GetUserByID(ctx, uid)
		if err != nil {
			return nil, err
		}
		u.PasswordHash, u.GoogleSubject = "", ""
		// Dicatat per pengguna agar ForgetUser bisa menghapus semua session-nya.
		s.cache.Track(ctx, keyUserSessions(uid), key, 4*ttlSession)
		return json.Marshal(cachedSession{User: u, CSRF: csrf, Expires: exp})
	})
	if err != nil {
		return cachedSession{}, err
	}
	var cs cachedSession
	err = json.Unmarshal(b, &cs)
	return cs, err
}

// ForgetUser menghapus cache semua session milik pengguna. Dipanggil setelah
// session pengguna dicabut di database (petugas dicabut) atau datanya berubah
// (penyelenggara diverifikasi).
func (s *Service) ForgetUser(ctx context.Context, userID string) {
	s.cache.InvalidateSet(ctx, keyUserSessions(userID))
}
