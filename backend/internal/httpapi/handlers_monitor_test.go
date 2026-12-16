package httpapi

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"ztix/internal/config"
	"ztix/internal/staff"
)

// Body pembuatan akun petugas tidak boleh menentukan role. Field role tidak
// ada di staff.AccountInput, sehingga decoder menolaknya sebagai field asing.
func TestCreateStaffAccountBodyRejectsRole(t *testing.T) {
	for body, wantErr := range map[string]bool{
		`{"name":"Budi","email":"budi@contoh.id","password":"rahasia-panjang"}`:                 false,
		`{"name":"Budi","email":"budi@contoh.id","password":"rahasia-panjang","role":"ADMIN"}`:  true,
		`{"name":"Budi","email":"budi@contoh.id","password":"rahasia-panjang","verified":true}`: true,
	} {
		r := httptest.NewRequest("POST", "/", strings.NewReader(body))
		var in staff.AccountInput
		err := decode(httptest.NewRecorder(), r, &in)
		if (err != nil) != wantErr {
			t.Fatalf("%s: err = %v, wantErr %v", body, err, wantErr)
		}
	}
}

func TestNewEndpointsRequireLogin(t *testing.T) {
	h := newTestAPI(config.Config{Env: "development"}, nil)
	const ev = "11111111-2222-3333-4444-555555555555"
	for _, c := range []struct{ method, path, body string }{
		{"GET", "/api/me/orders", ""},
		{"GET", "/api/organizer/orders", ""},
		{"GET", "/api/organizer/events/" + ev + "/staff", ""},
		{"POST", "/api/organizer/events/" + ev + "/staff/accounts", `{}`},
		{"DELETE", "/api/organizer/events/" + ev + "/staff/" + ev, `{}`},
		{"GET", "/api/organizer/events/" + ev + "/checkins", ""},
		{"GET", "/api/checkin/events", ""},
	} {
		if w := do(h, c.method, c.path, c.body); w.Code != http.StatusUnauthorized {
			t.Fatalf("%s %s tanpa login harus 401, dapat %d", c.method, c.path, w.Code)
		}
	}
}

func TestIsUUID(t *testing.T) {
	for s, want := range map[string]bool{
		"11111111-2222-3333-4444-555555555555": true,
		"ABCDEF12-abcd-4abc-8abc-0123456789ab": true,
		"x":                                    false,
		"11111111-2222-3333-4444-55555555555g": false,
		"111111112222-3333-4444-555555555555-": false,
		"' OR 1=1 --":                          false,
	} {
		if got := isUUID(s); got != want {
			t.Fatalf("isUUID(%q) = %v, want %v", s, got, want)
		}
	}
}

// Bucket yang kosong tidak boleh dibuang saat sweep, agar limiter per jam tidak
// ter-reset hanya karena penyelenggara menunggu beberapa menit.
func TestHourlyLimiterSurvivesSweep(t *testing.T) {
	rl := NewHourlyRateLimiter(20, 20) // sama dengan staffLimiter
	for i := 0; i < 20; i++ {
		if !rl.Allow("org") {
			t.Fatalf("permintaan ke-%d harus lolos", i+1)
		}
	}
	if rl.Allow("org") {
		t.Fatal("permintaan ke-21 dalam satu jam harus ditolak")
	}
	rl.mu.Lock()
	rl.sweep(time.Now().Add(15 * time.Minute)) // baru terisi sekitar 5 dari 20 token
	_, kept := rl.buckets["org"]
	rl.sweep(time.Now().Add(2 * time.Hour))
	_, keptLater := rl.buckets["org"]
	rl.mu.Unlock()
	if !kept {
		t.Fatal("bucket yang belum penuh tidak boleh dibuang")
	}
	if keptLater {
		t.Fatal("bucket yang sudah penuh kembali boleh dibuang")
	}
}
