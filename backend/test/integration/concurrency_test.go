package integration

import (
	"encoding/json"
	"net/http"
	"sync/atomic"
	"testing"

	"ztix/internal/domain"
)

// NFR-01, AC-01: banyak pembeli memilih kursi yang sama pada saat yang sama.
// Tepat satu yang mendapat hold, sisanya 409 SEAT_UNAVAILABLE.
func TestConcurrentHoldSameSeatOnlyOneWins(t *testing.T) {
	e := newEnv(t)
	ev := e.publishedEvent(eventOpts{})
	const buyers = 20
	clients := make([]*client, buyers)
	for i := range clients {
		clients[i] = e.session(e.user(domain.RoleBuyer))
	}
	seat := ev.Seats[0]

	var won, conflict, other atomic.Int32
	var winner atomic.Value
	parallel(buyers, func(i int) {
		r := clients[i].do(http.MethodPost, "/api/orders", map[string]any{
			"zoneId": ev.Seated, "selection": map[string]any{"seatIds": []string{seat}},
		})
		switch {
		case r.status == http.StatusCreated:
			won.Add(1)
			var o orderBody
			if json.Unmarshal(r.body, &o) == nil {
				winner.Store(o.ID)
			}
		case r.status == http.StatusConflict && r.errorCode(t) == "SEAT_UNAVAILABLE":
			conflict.Add(1)
		default:
			other.Add(1)
			t.Errorf("respons tak terduga %d: %s", r.status, r.body)
		}
	})
	if won.Load() != 1 || conflict.Load() != buyers-1 || other.Load() != 0 {
		t.Fatalf("menang %d, konflik %d, lain %d", won.Load(), conflict.Load(), other.Load())
	}
	held := scalar[string](t, `SELECT coalesce(held_by_order::text, '') FROM seats WHERE id = $1`, seat)
	if held != winner.Load() {
		t.Fatalf("kursi ditahan oleh %q, harus oleh pemenang %q", held, winner.Load())
	}
	if n := scalar[int](t, `SELECT count(*) FROM order_items WHERE seat_id = $1`, seat); n != 1 {
		t.Fatalf("kursi tercatat di %d order item, harus 1", n)
	}
}

// T2, NFR-01: kuota zona berdiri tidak pernah terlampaui walau diserbu bersamaan.
func TestStandingQuotaNeverOversold(t *testing.T) {
	e := newEnv(t)
	const capacity, buyers = 5, 12
	ev := e.publishedEvent(eventOpts{standingCapacity: capacity})
	clients := make([]*client, buyers)
	for i := range clients {
		clients[i] = e.session(e.user(domain.RoleBuyer))
	}
	var ok, rejected atomic.Int32
	parallel(buyers, func(i int) {
		r := clients[i].do(http.MethodPost, "/api/orders", map[string]any{
			"zoneId": ev.Standing, "selection": map[string]any{"quantity": 1},
		})
		switch r.status {
		case http.StatusCreated:
			ok.Add(1)
		case http.StatusConflict:
			rejected.Add(1)
		default:
			t.Errorf("respons tak terduga %d: %s", r.status, r.body)
		}
	})
	if ok.Load() != capacity || rejected.Load() != buyers-capacity {
		t.Fatalf("berhasil %d, ditolak %d; kapasitas %d", ok.Load(), rejected.Load(), capacity)
	}
	if held := scalar[int](t, `SELECT held_count FROM zones WHERE id = $1`, ev.Standing); held != capacity {
		t.Fatalf("held_count %d, harus %d", held, capacity)
	}
}

// AC-04: QR yang sama dipindai serentak dari beberapa perangkat. Hanya satu
// pindaian yang VALID, sisanya ALREADY_USED, dan semuanya tercatat di log.
func TestConcurrentCheckInOnlyOnce(t *testing.T) {
	e := newEnv(t)
	ev := e.publishedEvent(eventOpts{})
	buyer := e.session(e.user(domain.RoleBuyer))
	token := buyTicket(t, e, buyer, ev)

	staff := e.user(domain.RoleCheckInStaff)
	org := e.session(ev.Org)
	if r := org.do(http.MethodPost, "/api/organizer/events/"+ev.ID+"/staff", map[string]string{"email": staff.Email}); r.status != http.StatusNoContent && r.status != http.StatusOK {
		t.Fatalf("tugaskan petugas: %d %s", r.status, r.body)
	}
	const devices = 8
	scanners := make([]*client, devices)
	for i := range scanners {
		scanners[i] = e.session(staff)
	}
	var valid, used atomic.Int32
	parallel(devices, func(i int) {
		r := scanners[i].do(http.MethodPost, "/api/checkin", map[string]string{"eventId": ev.ID, "token": token})
		var res struct {
			Valid  bool   `json:"valid"`
			Reason string `json:"reason"`
		}
		if r.status != http.StatusOK || json.Unmarshal(r.body, &res) != nil {
			t.Errorf("check-in %d: %s", r.status, r.body)
			return
		}
		if res.Valid {
			valid.Add(1)
		} else if res.Reason == "ALREADY_USED" {
			used.Add(1)
		}
	})
	if valid.Load() != 1 || used.Load() != devices-1 {
		t.Fatalf("valid %d, ALREADY_USED %d", valid.Load(), used.Load())
	}
	logs := scalar[int](t, `SELECT count(*) FROM checkin_logs WHERE event_id = $1`, ev.ID)
	validLogs := scalar[int](t, `SELECT count(*) FROM checkin_logs WHERE event_id = $1 AND outcome = 'VALID'`, ev.ID)
	if logs != devices || validLogs != 1 {
		t.Fatalf("log %d (VALID %d), harus %d (VALID 1)", logs, validLogs, devices)
	}

	var mon struct {
		CheckedIn int `json:"checkedIn"`
		Logs      []struct {
			Outcome string `json:"outcome"`
		} `json:"logs"`
	}
	r := org.get("/api/organizer/events/" + ev.ID + "/checkins")
	r.json(t, &mon)
	if mon.CheckedIn != 1 || len(mon.Logs) != devices {
		t.Fatalf("monitoring: checkedIn %d, log %d", mon.CheckedIn, len(mon.Logs))
	}
}
