package integration

import (
	"bytes"
	"encoding/base64"
	"image"
	"image/png"
	"net/http"
	"strings"
	"testing"

	"ztix/internal/domain"
)

func pngBytes(t *testing.T, w, h int) []byte {
	t.Helper()
	var buf bytes.Buffer
	if err := png.Encode(&buf, image.NewRGBA(image.Rect(0, 0, w, h))); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func pngBase64(t *testing.T, w, h int) string {
	return base64.StdEncoding.EncodeToString(pngBytes(t, w, h))
}

// FR-06: banner diunggah penyelenggara ke bucket, tampil di daftar event
// bersama harga termurah, dan disajikan dari origin sendiri dengan aturan
// cache yang benar.
func TestBannerUploadServeAndVisibility(t *testing.T) {
	e := newEnv(t)
	ev := e.publishedEvent(eventOpts{})
	org := e.session(ev.Org)
	anon := e.anon()
	path := "/api/organizer/events/" + ev.ID + "/banner"

	svg := base64.StdEncoding.EncodeToString([]byte(`<svg xmlns="http://www.w3.org/2000/svg"><script>alert(1)</script></svg>`))
	if r := org.do(http.MethodPut, path, map[string]string{"data": svg}); r.status != http.StatusBadRequest {
		t.Fatalf("SVG harus ditolak 400, dapat %d", r.status)
	}
	if r := org.do(http.MethodPut, path, map[string]string{"data": pngBase64(t, 1200, 1200)}); r.status != http.StatusBadRequest {
		t.Fatalf("banner persegi harus ditolak 400 karena rasio, dapat %d", r.status)
	}
	intruder := e.session(e.user(domain.RoleOrganizer))
	if r := intruder.do(http.MethodPut, path, map[string]string{"data": pngBase64(t, 1280, 800)}); r.status != http.StatusNotFound {
		t.Fatalf("penyelenggara lain harus 404, dapat %d", r.status)
	}
	if n := len(e.banners.keys()); n != 0 {
		t.Fatalf("unggahan yang ditolak tidak boleh masuk bucket, ada %d objek", n)
	}

	var put struct {
		ImageURL string `json:"imageUrl"`
	}
	r := org.do(http.MethodPut, path, map[string]string{"data": pngBase64(t, 1280, 800)})
	if r.status != http.StatusOK {
		t.Fatalf("unggah banner: %d %s", r.status, r.body)
	}
	r.json(t, &put)
	if !strings.HasPrefix(put.ImageURL, "/api/events/"+ev.ID+"/banner?v=") {
		t.Fatalf("imageUrl salah: %q", put.ImageURL)
	}
	first := e.banners.keys()
	if len(first) != 1 || !strings.HasPrefix(first[0], "events/"+ev.ID+"/") || !strings.HasSuffix(first[0], ".png") {
		t.Fatalf("objek banner di bucket salah: %v", first)
	}

	var list []struct {
		ID       string `json:"id"`
		ImageURL string `json:"imageUrl"`
		MinPrice *int64 `json:"minPrice"`
	}
	anon.get("/api/events").json(t, &list)
	found := false
	for _, x := range list {
		if x.ID == ev.ID {
			found = true
			// Zona berdiri 75.000 lebih murah dari kursi Reguler 100.000.
			if x.ImageURL != put.ImageURL || x.MinPrice == nil || *x.MinPrice != 75_000 {
				t.Fatalf("kartu event: imageUrl %q minPrice %v", x.ImageURL, x.MinPrice)
			}
		}
	}
	if !found {
		t.Fatal("event tidak ada di daftar publik")
	}

	img := anon.get(put.ImageURL)
	if img.status != http.StatusOK || img.header.Get("Content-Type") != "image/png" {
		t.Fatalf("ambil banner: %d %s", img.status, img.header.Get("Content-Type"))
	}
	if cc := img.header.Get("Cache-Control"); !strings.Contains(cc, "public") || !strings.Contains(cc, "immutable") {
		t.Fatalf("banner event tayang harus bisa di-cache publik, dapat %q", cc)
	}
	if !bytes.HasPrefix(img.body, []byte("\x89PNG")) {
		t.Fatal("isi banner bukan PNG")
	}

	// Mengganti banner menghapus objek lama dari bucket.
	if r := org.do(http.MethodPut, path, map[string]string{"data": pngBase64(t, 1600, 800)}); r.status != http.StatusOK {
		t.Fatalf("ganti banner: %d %s", r.status, r.body)
	}
	if now := e.banners.keys(); len(now) != 1 || now[0] == first[0] {
		t.Fatalf("objek lama harus terhapus dan diganti satu objek baru: sebelum %v sesudah %v", first, now)
	}

	// Banner event yang belum tayang hanya untuk pemiliknya.
	draft := e.publishedEvent(eventOpts{draft: true})
	draftOrg := e.session(draft.Org)
	if r := draftOrg.do(http.MethodPut, "/api/organizer/events/"+draft.ID+"/banner", map[string]string{"data": pngBase64(t, 1280, 800)}); r.status != http.StatusOK {
		t.Fatalf("unggah banner draft: %d %s", r.status, r.body)
	}
	if r := anon.get("/api/events/" + draft.ID + "/banner"); r.status != http.StatusNotFound {
		t.Fatalf("banner draft untuk publik harus 404, dapat %d", r.status)
	}
	own := draftOrg.get("/api/events/" + draft.ID + "/banner")
	if own.status != http.StatusOK || !strings.Contains(own.header.Get("Cache-Control"), "no-store") {
		t.Fatalf("pemilik melihat banner draft tanpa cache bersama: %d %q", own.status, own.header.Get("Cache-Control"))
	}

	if r := org.do(http.MethodDelete, path, nil); r.status != http.StatusNoContent {
		t.Fatalf("hapus banner: %d", r.status)
	}
	if r := anon.get("/api/events/" + ev.ID + "/banner"); r.status != http.StatusNotFound {
		t.Fatalf("banner yang dihapus harus 404, dapat %d", r.status)
	}
	for _, k := range e.banners.keys() {
		if strings.HasPrefix(k, "events/"+ev.ID+"/") {
			t.Fatalf("objek banner yang dihapus masih ada di bucket: %s", k)
		}
	}
}

// Banner lama yang masih berupa bytea di event_banners (sebelum migrasi 0006)
// tetap tampil, lalu barisnya dihapus saat penyelenggara mengunggah ulang.
func TestLegacyBannerStillServedUntilReplaced(t *testing.T) {
	e := newEnv(t)
	ev := e.publishedEvent(eventOpts{})
	if _, err := testDB.Exec(`INSERT INTO event_banners (event_id, content_type, data, width, height) VALUES ($1,'image/png',$2,640,400)`,
		ev.ID, pngBytes(t, 640, 400)); err != nil {
		t.Fatal(err)
	}
	var got struct {
		Event struct {
			ImageURL string `json:"imageUrl"`
		} `json:"event"`
	}
	e.anon().get("/api/events/"+ev.ID).json(t, &got)
	if got.Event.ImageURL == "" {
		t.Fatal("event dengan banner lama harus punya imageUrl")
	}
	if r := e.anon().get(got.Event.ImageURL); r.status != http.StatusOK || !bytes.HasPrefix(r.body, []byte("\x89PNG")) {
		t.Fatalf("banner lama harus tetap tersaji: %d", r.status)
	}
	org := e.session(ev.Org)
	if r := org.do(http.MethodPut, "/api/organizer/events/"+ev.ID+"/banner", map[string]string{"data": pngBase64(t, 1280, 800)}); r.status != http.StatusOK {
		t.Fatalf("unggah ulang: %d %s", r.status, r.body)
	}
	if n := scalar[int](t, `SELECT count(*) FROM event_banners WHERE event_id = $1`, ev.ID); n != 0 {
		t.Fatalf("banner lama harus terhapus setelah unggah ulang, sisa %d", n)
	}
}

// Denah venue: kriteria ukuran, URL di detail event, dan posisi panggung zona.
func TestVenueMapAndStagePosition(t *testing.T) {
	e := newEnv(t)
	ev := e.publishedEvent(eventOpts{})
	org := e.session(ev.Org)
	path := "/api/organizer/events/" + ev.ID + "/venue-map"

	if r := org.do(http.MethodPut, path, map[string]string{"data": pngBase64(t, 800, 600)}); r.status != http.StatusBadRequest {
		t.Fatalf("denah dengan sisi terpanjang < 1000 px harus 400, dapat %d", r.status)
	}
	var put struct {
		ImageURL string `json:"imageUrl"`
	}
	r := org.do(http.MethodPut, path, map[string]string{"data": pngBase64(t, 1600, 1200)})
	if r.status != http.StatusOK {
		t.Fatalf("unggah denah: %d %s", r.status, r.body)
	}
	r.json(t, &put)
	if !strings.HasPrefix(put.ImageURL, "/api/events/"+ev.ID+"/venue-map?v=") {
		t.Fatalf("URL denah salah: %q", put.ImageURL)
	}
	if n := len(e.venueMap.keys()); n != 1 || len(e.banners.keys()) != 0 {
		t.Fatalf("denah harus masuk bucket denah saja: denah %d banner %d", n, len(e.banners.keys()))
	}

	var detail struct {
		Event struct {
			VenueMapURL string `json:"venueMapUrl"`
		} `json:"event"`
		Zones []struct {
			Type          string `json:"type"`
			StagePosition string `json:"stagePosition"`
		} `json:"zones"`
	}
	e.anon().get("/api/events/"+ev.ID).json(t, &detail)
	if detail.Event.VenueMapURL != put.ImageURL {
		t.Fatalf("venueMapUrl di detail event %q, harus %q", detail.Event.VenueMapURL, put.ImageURL)
	}
	if img := e.anon().get(put.ImageURL); img.status != http.StatusOK || img.header.Get("Content-Type") != "image/png" {
		t.Fatalf("ambil denah: %d", img.status)
	}
	for _, z := range detail.Zones {
		if z.Type == "SEATED" && z.StagePosition != "TOP" {
			t.Fatalf("zona kursi tanpa pilihan panggung harus TOP, dapat %q", z.StagePosition)
		}
	}

	// Zona baru dengan panggung di kanan, dan nilai yang tidak dikenal ditolak.
	draft := e.publishedEvent(eventOpts{draft: true})
	draftOrg := e.session(draft.Org)
	zonePath := "/api/organizer/events/" + draft.ID + "/zones/seated"
	zone := func(pos string) response {
		return draftOrg.do(http.MethodPost, zonePath, map[string]any{
			"name": "Balkon " + pos, "priceRegular": 50_000, "priceVip": 0, "stagePosition": pos,
			"layout": map[string]any{"cells": []string{"RRR", "RRR"}},
		})
	}
	if r := zone("DIAGONAL"); r.status != http.StatusBadRequest {
		t.Fatalf("posisi panggung tidak dikenal harus 400, dapat %d", r.status)
	}
	if r := zone("RIGHT"); r.status != http.StatusCreated {
		t.Fatalf("zona dengan panggung kanan: %d %s", r.status, r.body)
	}
	if pos := scalar[string](t, `SELECT stage_position FROM zones WHERE event_id = $1 AND name = 'Balkon RIGHT'`, draft.ID); pos != "RIGHT" {
		t.Fatalf("stage_position tersimpan %q", pos)
	}

	if r := org.do(http.MethodDelete, path, nil); r.status != http.StatusNoContent {
		t.Fatalf("hapus denah: %d", r.status)
	}
	if n := len(e.venueMap.keys()); n != 0 {
		t.Fatalf("objek denah harus terhapus, sisa %d", n)
	}
	if r := org.do(http.MethodDelete, path, nil); r.status != http.StatusNotFound {
		t.Fatalf("hapus denah yang sudah tidak ada harus 404, dapat %d", r.status)
	}
}
