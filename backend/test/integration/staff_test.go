package integration

import (
	"net/http"
	"testing"

	"ztix/internal/domain"
)

// US-08: Event Partner membuat akun petugas, petugas melihat event tugasnya,
// lalu akses dicabut dan session petugas ikut dihapus.
func TestStaffAccountLifecycle(t *testing.T) {
	e := newEnv(t)
	ev := e.publishedEvent(eventOpts{})
	org := e.session(ev.Org)
	base := "/api/organizer/events/" + ev.ID + "/staff"

	// Field role ditolak: akun petugas tidak bisa dinaikkan menjadi admin.
	if r := org.do(http.MethodPost, base+"/accounts", map[string]string{
		"name": "Petugas", "email": "petugas-role@it.ztix.test", "password": itPassword, "role": "ADMIN",
	}); r.status != http.StatusBadRequest {
		t.Fatalf("body dengan role harus 400, dapat %d", r.status)
	}

	email := "petugas-" + ev.ID[:8] + "@it.ztix.test"
	var m struct {
		ID    string `json:"id"`
		Email string `json:"email"`
	}
	r := org.do(http.MethodPost, base+"/accounts", map[string]string{"name": "Petugas Pintu", "email": email, "password": itPassword})
	if r.status != http.StatusCreated {
		t.Fatalf("buat akun petugas: %d %s", r.status, r.body)
	}
	r.json(t, &m)
	if role := scalar[string](t, `SELECT role FROM users WHERE id = $1`, m.ID); role != string(domain.RoleCheckInStaff) {
		t.Fatalf("role akun baru %s", role)
	}
	if r := org.do(http.MethodPost, base+"/accounts", map[string]string{"name": "Ganda", "email": email, "password": itPassword}); r.status != http.StatusConflict {
		t.Fatalf("email ganda harus 409, dapat %d", r.status)
	}

	staffUser := domain.User{ID: m.ID, Email: email}
	staff := e.session(staffUser)
	var evs []struct {
		ID string `json:"id"`
	}
	staff.get("/api/checkin/events").json(t, &evs)
	if len(evs) != 1 || evs[0].ID != ev.ID {
		t.Fatalf("petugas harus melihat satu event tugasnya: %+v", evs)
	}

	// Penyelenggara lain tidak bisa melihat atau mencabut petugas event ini.
	intruder := e.session(e.user(domain.RoleOrganizer))
	if r := intruder.get(base); r.status != http.StatusNotFound {
		t.Fatalf("daftar petugas event orang lain harus 404, dapat %d", r.status)
	}
	if r := intruder.do(http.MethodDelete, base+"/"+m.ID, nil); r.status != http.StatusNotFound {
		t.Fatalf("cabut petugas event orang lain harus 404, dapat %d", r.status)
	}

	if r := org.do(http.MethodDelete, base+"/"+m.ID, nil); r.status != http.StatusNoContent {
		t.Fatalf("cabut petugas: %d %s", r.status, r.body)
	}
	if r := staff.get("/api/checkin/events"); r.status != http.StatusUnauthorized {
		t.Fatalf("session petugas harus dihapus setelah penugasan terakhir dicabut, dapat %d", r.status)
	}
	if n := scalar[int](t, `SELECT count(*) FROM audit_logs WHERE action IN ('staff.create','staff.remove') AND target LIKE '%' || $1 || '%'`, m.ID); n < 2 {
		t.Fatalf("audit log staff.create dan staff.remove harus tercatat, dapat %d", n)
	}
}
