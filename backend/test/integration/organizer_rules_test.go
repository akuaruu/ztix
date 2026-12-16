package integration

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"ztix/internal/domain"
	"ztix/internal/event"
	"ztix/internal/idgen"
	"ztix/internal/store/postgres"
)

// AC-09, FR-02: penyelenggara yang belum diverifikasi admin ditolak di semua
// endpoint penyelenggara, lalu langsung bisa masuk setelah diverifikasi.
func TestUnverifiedOrganizerBlocked(t *testing.T) {
	e := newEnv(t)
	id := idgen.UUID()
	u := domain.User{ID: id, Name: "IT Belum Verifikasi", Email: "unverified-" + id[:8] + "@it.ztix.test",
		Role: domain.RoleOrganizer, PasswordHash: itPasswordPH, Verified: false}
	if err := postgres.NewUserRepository(e.db).CreateUser(context.Background(), u); err != nil {
		t.Fatal(err)
	}
	org := e.session(u)

	calls := []struct{ method, path string }{
		{http.MethodGet, "/api/organizer/events"},
		{http.MethodPost, "/api/organizer/events"},
		{http.MethodGet, "/api/organizer/templates"},
		{http.MethodGet, "/api/organizer/orders"},
	}
	for _, c := range calls {
		r := org.do(c.method, c.path, map[string]any{})
		if r.status != http.StatusForbidden || r.errorCode(t) != "ORGANIZER_NOT_VERIFIED" {
			t.Fatalf("%s %s: harus 403 ORGANIZER_NOT_VERIFIED, dapat %d %s", c.method, c.path, r.status, r.body)
		}
	}
	if n := scalar[int](t, `SELECT count(*) FROM events WHERE organizer_id = $1`, u.ID); n != 0 {
		t.Fatalf("penyelenggara belum terverifikasi tidak boleh membuat event, ada %d", n)
	}

	admin := e.session(e.user(domain.RoleAdmin))
	if r := admin.do(http.MethodPost, "/api/admin/organizers/"+u.ID+"/verify", map[string]any{}); r.status >= 300 {
		t.Fatalf("verifikasi admin: %d %s", r.status, r.body)
	}
	if r := org.get("/api/organizer/events"); r.status != http.StatusOK {
		t.Fatalf("setelah diverifikasi harus 200, dapat %d %s", r.status, r.body)
	}
}

// FR-15, AC-07, FR-05: angka statistik per zona sesuai order yang lunas dan
// ditahan, layout terkunci setelah penjualan pertama, dan template orang lain
// tidak bisa dipakai.
func TestSalesStatsAndLayoutLock(t *testing.T) {
	e := newEnv(t)
	ev := e.publishedEvent(eventOpts{})
	org := e.session(ev.Org)

	// Kursi Seats[2] adalah VIP (baris pertama "VV.VV") seharga Rp250.000.
	buyTicket(t, e, e.session(e.user(domain.RoleBuyer)), ev)

	// Satu tiket berdiri lunas dan dua tiket berdiri hanya ditahan.
	paid := e.session(e.user(domain.RoleBuyer))
	o, r := paid.createOrder(ev.Standing, domain.Selection{Quantity: 1})
	if r.status != http.StatusCreated {
		t.Fatalf("order berdiri: %d %s", r.status, r.body)
	}
	if r := paid.checkout(o.ID); r.status != http.StatusOK {
		t.Fatalf("checkout: %d %s", r.status, r.body)
	}
	if r := e.webhook(webhookToken, webhookBody("payment.capture", o.Code, o.Total, "SUCCEEDED")); r.status != http.StatusOK {
		t.Fatalf("webhook: %d %s", r.status, r.body)
	}
	if _, r := e.session(e.user(domain.RoleBuyer)).createOrder(ev.Standing, domain.Selection{Quantity: 2}); r.status != http.StatusCreated {
		t.Fatalf("hold berdiri: %d %s", r.status, r.body)
	}

	stats := func() map[string]event.ZoneStats {
		t.Helper()
		var list []event.ZoneStats
		res := org.get("/api/organizer/events/" + ev.ID + "/stats")
		if res.status != http.StatusOK {
			t.Fatalf("stats: %d %s", res.status, res.body)
		}
		res.json(t, &list)
		out := map[string]event.ZoneStats{}
		for _, s := range list {
			out[s.ZoneName] = s
		}
		return out
	}
	st := stats()
	if got := st["Tribun"]; got.Sold != 1 || got.Held != 0 || got.Capacity != 8 || got.Revenue != 250_000 {
		t.Fatalf("statistik zona kursi salah: %+v", got)
	}
	if got := st["Festival"]; got.Sold != 1 || got.Held != 2 || got.Capacity != 50 || got.Revenue != 75_000 {
		t.Fatalf("statistik zona berdiri salah: %+v", got)
	}

	// Data milik penyelenggara lain dijawab 404.
	other := e.session(e.user(domain.RoleOrganizer))
	if r := other.get("/api/organizer/events/" + ev.ID + "/stats"); r.status != http.StatusNotFound {
		t.Fatalf("statistik event orang lain harus 404, dapat %d", r.status)
	}

	// AC-07: setelah penjualan pertama, zona kursi baru ditolak.
	add := org.do(http.MethodPost, "/api/organizer/events/"+ev.ID+"/zones/seated", map[string]any{
		"name": "Balkon", "priceRegular": 50_000, "layout": map[string]any{"cells": []string{"RR"}},
	})
	if add.status != http.StatusConflict {
		t.Fatalf("layout terkunci harus 409, dapat %d %s", add.status, add.body)
	}
	// Memblokir kursi yang belum terjual tetap bisa, dan kapasitas statistik ikut berkurang.
	block := org.do(http.MethodPost, "/api/organizer/zones/"+ev.Seated+"/seats/"+ev.Seats[0]+"/block", map[string]any{"blocked": true})
	if block.status >= 300 {
		t.Fatalf("blokir kursi saat layout terkunci: %d %s", block.status, block.body)
	}
	if got := stats()["Tribun"]; got.Capacity != 7 {
		t.Fatalf("kursi diblokir tidak dihitung kapasitas, dapat %+v", got)
	}

	// FR-05: template milik penyelenggara lain tidak bisa dipakai.
	draft := e.publishedEvent(eventOpts{draft: true})
	if _, err := e.events.AddSeatedZone(context.Background(), draft.Org.ID, draft.ID, event.SeatedZoneInput{
		Name: "Simpan", Layout: event.LayoutInput{Cells: []string{"RRR"}}, SaveAsTemplate: "Template IT",
	}); err != nil {
		t.Fatal(err)
	}
	tplID := scalar[string](t, `SELECT id FROM layout_templates WHERE organizer_id = $1`, draft.Org.ID)
	var tpls []event.TemplateSummary
	e.session(draft.Org).get("/api/organizer/templates").json(t, &tpls)
	if len(tpls) != 1 || tpls[0].ID != tplID || tpls[0].Columns != 3 {
		t.Fatalf("template pemilik harus tampil: %+v", tpls)
	}
	otherDraft := e.publishedEvent(eventOpts{draft: true})
	r = e.session(otherDraft.Org).do(http.MethodPost, "/api/organizer/events/"+otherDraft.ID+"/zones/seated", map[string]any{
		"name": "Curian", "templateId": tplID, "layout": map[string]any{"cells": []string{"R"}},
	})
	if r.status != http.StatusNotFound || strings.Contains(string(r.body), "RRR") {
		t.Fatalf("template orang lain harus 404, dapat %d %s", r.status, r.body)
	}
}
