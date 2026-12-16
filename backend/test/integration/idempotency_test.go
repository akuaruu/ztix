package integration

import (
	"net/http"
	"sync"
	"testing"
	"time"

	"ztix/internal/domain"
)

// Pembeli menekan Pesan berkali-kali (atau browser mengirim ulang) dengan
// Idempotency-Key yang sama secara serentak. Hasilnya harus tepat satu order,
// dan kuota maupun kursi hanya ditahan sekali.
func TestOrderIdempotencyKeyUnderConcurrency(t *testing.T) {
	e := newEnv(t)
	ev := e.publishedEvent(eventOpts{standingCapacity: 10})
	// orderLimiter mengizinkan burst 5 per pembeli, jadi setiap kasus memakai
	// pembeli sendiri.
	first := e.session(e.user(domain.RoleBuyer))

	cases := []struct {
		name string
		zone string
		sel  domain.Selection
		key  string
	}{
		{"berdiri", ev.Standing, domain.Selection{Quantity: 2}, "it-standing-key-0000000001"},
		{"kursi", ev.Seated, domain.Selection{SeatIDs: ev.Seats[:2]}, "it-seated-key-00000000001"},
	}
	for i, c := range cases {
		buyer := first
		if i > 0 {
			buyer = e.session(e.user(domain.RoleBuyer))
		}
		const n = 5
		var mu sync.Mutex
		ids := map[string]bool{}
		created, replayed := 0, 0
		parallel(n, func(int) {
			r := buyer.do(http.MethodPost, "/api/orders", map[string]any{"zoneId": c.zone, "selection": c.sel},
				"Idempotency-Key", c.key)
			var o orderBody
			if r.status == http.StatusCreated || r.status == http.StatusOK {
				r.json(t, &o)
			}
			mu.Lock()
			defer mu.Unlock()
			switch r.status {
			case http.StatusCreated:
				created++
			case http.StatusOK:
				replayed++
				if r.header.Get("Idempotent-Replayed") != "true" {
					t.Errorf("%s: respons ulang harus berheader Idempotent-Replayed", c.name)
				}
			default:
				t.Errorf("%s: status %d %s", c.name, r.status, r.body)
				return
			}
			ids[o.ID] = true
		})
		if created != 1 || replayed != n-1 || len(ids) != 1 {
			t.Fatalf("%s: harus 1 dibuat dan %d diulang dengan ID sama, dapat dibuat=%d diulang=%d id=%d",
				c.name, n-1, created, replayed, len(ids))
		}
		var orderID string
		for id := range ids {
			orderID = id
		}
		if got := scalar[int](t, `SELECT count(*) FROM orders WHERE buyer_id = $1 AND zone_id = $2`, buyer.user.ID, c.zone); got != 1 {
			t.Fatalf("%s: order di database %d, harus 1", c.name, got)
		}
		if c.name == "berdiri" {
			if held := scalar[int](t, `SELECT held_count FROM zones WHERE id = $1`, c.zone); held != 2 {
				t.Fatalf("kuota ditahan %d, harus 2 (tidak boleh dobel)", held)
			}
		} else {
			if held := scalar[int](t, `SELECT count(*) FROM seats WHERE held_by_order = $1 AND status = 'HELD'`, orderID); held != 2 {
				t.Fatalf("kursi ditahan order ini %d, harus 2", held)
			}
		}
	}

	// Kunci yang sama untuk pesanan berbeda ditolak tanpa hold baru. Tunggu satu
	// token rate limiter terisi lagi (20 per menit).
	time.Sleep(3500 * time.Millisecond)
	r := first.do(http.MethodPost, "/api/orders", map[string]any{"zoneId": ev.Standing, "selection": domain.Selection{Quantity: 3}},
		"Idempotency-Key", cases[0].key)
	if r.status != http.StatusUnprocessableEntity || r.errorCode(t) != "IDEMPOTENCY_KEY_REUSED" {
		t.Fatalf("kunci dipakai ulang untuk isi berbeda harus 422, dapat %d %s", r.status, r.body)
	}
	if held := scalar[int](t, `SELECT held_count FROM zones WHERE id = $1`, ev.Standing); held != 2 {
		t.Fatalf("kuota berubah menjadi %d setelah penolakan", held)
	}
}

// Dua tab atau klik ganda pada tombol Bayar mengirim checkout serentak. Hanya
// satu charge yang boleh dibuat ke gateway, sehingga pembeli tidak pernah
// melihat dua kode bayar untuk satu order.
func TestConcurrentCheckoutSingleCharge(t *testing.T) {
	e := newEnv(t)
	e.gateway.delay = 300 * time.Millisecond
	ev := e.publishedEvent(eventOpts{})
	buyer := e.session(e.user(domain.RoleBuyer))
	o, r := buyer.createOrder(ev.Standing, domain.Selection{Quantity: 1})
	if r.status != http.StatusCreated {
		t.Fatalf("buat order: %d %s", r.status, r.body)
	}

	const n = 8
	var mu sync.Mutex
	ok, busy := 0, 0
	vas := map[string]bool{}
	parallel(n, func(int) {
		r := buyer.checkout(o.ID)
		mu.Lock()
		defer mu.Unlock()
		switch {
		case r.status == http.StatusOK:
			ok++
			var ins domain.PaymentInstruction
			r.json(t, &ins)
			vas[ins.VANumber+"|"+ins.ExpiresAt.String()] = true
		case r.status == http.StatusConflict && r.errorCode(t) == "PAYMENT_IN_PROGRESS":
			busy++
			if r.header.Get("Retry-After") == "" {
				t.Errorf("PAYMENT_IN_PROGRESS harus memberi Retry-After")
			}
		default:
			t.Errorf("status tak terduga %d %s", r.status, r.body)
		}
	})
	if e.gateway.count() != 1 {
		t.Fatalf("gateway dipanggil %d kali, harus 1", e.gateway.count())
	}
	if ok < 1 || ok+busy != n || len(vas) != 1 {
		t.Fatalf("ok=%d sibuk=%d instruksi berbeda=%d", ok, busy, len(vas))
	}
	// Setelah reservasi selesai, checkout ulang mengembalikan instruksi yang sama.
	if r := buyer.checkout(o.ID); r.status != http.StatusOK || e.gateway.count() != 1 {
		t.Fatalf("checkout ulang: %d, charge %d", r.status, e.gateway.count())
	}
	if got := scalar[int](t, `SELECT count(*) FROM payments WHERE order_id = $1`, o.ID); got != 1 {
		t.Fatalf("baris payments %d, harus 1", got)
	}

	// Pembatalan ganda tetap 204.
	for i := 0; i < 2; i++ {
		if r := buyer.do(http.MethodPost, "/api/orders/"+o.ID+"/cancel", nil); r.status != http.StatusNoContent {
			t.Fatalf("pembatalan ke-%d: %d %s", i+1, r.status, r.body)
		}
	}
}
