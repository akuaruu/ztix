package integration

import (
	"encoding/json"
	"net/http"
	"sync/atomic"
	"testing"
	"time"

	"ztix/internal/domain"
)

// createEventHTTP membuat event draft lewat endpoint penyelenggara dan
// mengembalikan respons mentahnya.
func createEventHTTP(org *client, capacity any) response {
	now := time.Now()
	body := map[string]any{
		"title": "Layout " + org.user.ID[:8], "venueName": "Aula Layout",
		"startAt": now.Add(30 * 24 * time.Hour), "salesStart": now.Add(-time.Hour), "salesEnd": now.Add(20 * 24 * time.Hour),
		"maxTicketsPerOrder": 4, "holdMinutes": 15,
	}
	if capacity != nil {
		body["venueCapacity"] = capacity
	}
	return org.do(http.MethodPost, "/api/organizer/events", body)
}

// FR-04: sel S menjadi panggung di dalam grid (bukan kursi), dan kapasitas
// izin venue membatasi total kursi ditambah kuota berdiri.
func TestStageCellsAndVenueCapacity(t *testing.T) {
	e := newEnv(t)
	org := e.session(e.user(domain.RoleOrganizer))

	if r := createEventHTTP(org, nil); r.status != http.StatusBadRequest {
		t.Fatalf("event tanpa kapasitas izin venue harus 400, dapat %d %s", r.status, r.body)
	}
	r := createEventHTTP(org, 20)
	if r.status != http.StatusCreated {
		t.Fatalf("buat event: %d %s", r.status, r.body)
	}
	var created struct {
		ID            string `json:"id"`
		VenueCapacity int    `json:"venueCapacity"`
	}
	r.json(t, &created)
	if created.VenueCapacity != 20 {
		t.Fatalf("venueCapacity %d, harus 20", created.VenueCapacity)
	}
	base := "/api/organizer/events/" + created.ID

	// Catwalk bentuk T: 4 kursi, dua persegi panggung.
	r = org.do(http.MethodPost, base+"/zones/seated", map[string]any{
		"name": "Tribun", "priceRegular": 50_000, "priceVip": 0, "stagePosition": "NONE",
		"layout": map[string]any{"cells": []string{"RSSSR", "R.S.R"}},
	})
	if r.status != http.StatusCreated {
		t.Fatalf("zona dengan sel S: %d %s", r.status, r.body)
	}
	if n := scalar[int](t, `SELECT count(*) FROM seats s JOIN zones z ON z.id = s.zone_id WHERE z.event_id = $1`, created.ID); n != 4 {
		t.Fatalf("sel S tidak boleh jadi kursi: %d kursi", n)
	}
	raw := scalar[string](t, `SELECT stage_areas::text FROM zones WHERE event_id = $1`, created.ID)
	var stored []domain.StageArea
	if err := json.Unmarshal([]byte(raw), &stored); err != nil || len(stored) != 2 ||
		stored[0] != (domain.StageArea{Row: 0, Col: 1, Rows: 1, Cols: 3}) || stored[1] != (domain.StageArea{Row: 1, Col: 2, Rows: 1, Cols: 1}) {
		t.Fatalf("stage_areas tersimpan salah: %s (%v)", raw, err)
	}

	if r := org.do(http.MethodPost, base+"/zones/standing", map[string]any{"name": "Festival", "capacity": 17, "price": 10_000}); r.status != http.StatusBadRequest {
		t.Fatalf("4 kursi + 17 kuota melebihi 20 dan harus 400, dapat %d %s", r.status, r.body)
	}
	if r := org.do(http.MethodPost, base+"/zones/standing", map[string]any{"name": "Festival", "capacity": 16, "price": 10_000}); r.status != http.StatusCreated {
		t.Fatalf("4 + 16 tepat 20 harus diterima: %d %s", r.status, r.body)
	}

	var detail struct {
		Event struct {
			VenueCapacity int `json:"venueCapacity"`
			CapacityUsed  int `json:"capacityUsed"`
		} `json:"event"`
		Zones []struct {
			Type       string             `json:"type"`
			StageAreas []domain.StageArea `json:"stageAreas"`
		} `json:"zones"`
	}
	org.get(base).json(t, &detail)
	if detail.Event.VenueCapacity != 20 || detail.Event.CapacityUsed != 20 {
		t.Fatalf("kapasitas di detail event salah: %+v", detail.Event)
	}
	for _, z := range detail.Zones {
		if z.Type == "SEATED" && len(z.StageAreas) != 2 {
			t.Fatalf("stageAreas zona kursi harus 2 persegi, dapat %+v", z.StageAreas)
		}
		if z.Type == "STANDING" && (z.StageAreas == nil || len(z.StageAreas) != 0) {
			t.Fatalf("stageAreas zona berdiri harus array kosong, dapat %+v", z.StageAreas)
		}
	}
}

// Dua zona yang ditambahkan serentak tidak boleh sama-sama lolos memakai sisa
// kapasitas yang sama: baris event dikunci FOR UPDATE sebelum menghitung.
func TestVenueCapacityUnderConcurrency(t *testing.T) {
	e := newEnv(t)
	org := e.session(e.user(domain.RoleOrganizer))
	r := createEventHTTP(org, 10)
	if r.status != http.StatusCreated {
		t.Fatalf("buat event: %d %s", r.status, r.body)
	}
	var created struct {
		ID string `json:"id"`
	}
	r.json(t, &created)

	var ok atomic.Int32
	parallel(6, func(i int) {
		r := org.do(http.MethodPost, "/api/organizer/events/"+created.ID+"/zones/standing",
			map[string]any{"name": "Zona " + string(rune('A'+i)), "capacity": 3, "price": 10_000})
		if r.status == http.StatusCreated {
			ok.Add(1)
		} else if r.status != http.StatusBadRequest {
			t.Errorf("status tak terduga %d %s", r.status, r.body)
		}
	})
	if ok.Load() != 3 {
		t.Fatalf("kapasitas 10 dengan zona 3 orang harus menerima tepat 3 zona, diterima %d", ok.Load())
	}
	if used := scalar[int](t, `SELECT COALESCE(sum(capacity), 0) FROM zones WHERE event_id = $1`, created.ID); used > 10 {
		t.Fatalf("total kuota %d melebihi kapasitas venue 10", used)
	}
}
