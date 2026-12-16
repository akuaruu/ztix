package integration

import (
	"context"
	"net/http"
	"net/url"
	"testing"

	"ztix/internal/domain"
)

type pageBody struct {
	Orders []struct {
		ID         string             `json:"id"`
		Code       string             `json:"code"`
		Status     domain.OrderStatus `json:"status"`
		BuyerEmail string             `json:"buyerEmail"`
	} `json:"orders"`
	Page       int                        `json:"page"`
	PageSize   int                        `json:"pageSize"`
	Total      int                        `json:"total"`
	TotalPages int                        `json:"totalPages"`
	Counts     map[domain.OrderStatus]int `json:"counts"`
	Summary    *struct {
		Revenue     int64 `json:"revenue"`
		TicketsSold int   `json:"ticketsSold"`
	} `json:"summary"`
}

// Pagination, filter status, pencarian, dan isolasi data antarpengguna lewat HTTP.
func TestOrderPaginationFilterAndIsolation(t *testing.T) {
	e := newEnv(t)
	ev := e.publishedEvent(eventOpts{})
	other := e.publishedEvent(eventOpts{})
	buyerUser := e.user(domain.RoleBuyer)
	buyer := e.session(buyerUser)
	stranger := e.session(e.user(domain.RoleBuyer))
	ctx := context.Background()

	// Lima order zona berdiri dibuat lewat service agar tidak tertahan rate limit
	// pembuatan order (20 per menit per pembeli, burst 5).
	var ids []string
	for i := 0; i < 5; i++ {
		o, err := e.comps.Orders.CreateOrder(ctx, buyerUser.ID, ev.Standing, domain.Selection{Quantity: 1})
		if err != nil {
			t.Fatalf("order %d: %v", i, err)
		}
		ids = append(ids, o.ID)
	}
	// Dua order dibatalkan, satu dilunasi lewat webhook.
	for _, id := range ids[:2] {
		if r := buyer.do(http.MethodPost, "/api/orders/"+id+"/cancel", nil); r.status != http.StatusNoContent {
			t.Fatalf("batal: %d %s", r.status, r.body)
		}
	}
	paidID := ids[4]
	if r := buyer.checkout(paidID); r.status != http.StatusOK {
		t.Fatalf("checkout: %d %s", r.status, r.body)
	}
	code := scalar[string](t, `SELECT code FROM orders WHERE id = $1`, paidID)
	total := scalar[int64](t, `SELECT total FROM orders WHERE id = $1`, paidID)
	if r := e.webhook(webhookToken, webhookBody("payment.capture", code, total, "SUCCEEDED")); r.status != http.StatusOK {
		t.Fatalf("webhook: %d %s", r.status, r.body)
	}

	var p pageBody
	buyer.get("/api/me/orders?pageSize=2").json(t, &p)
	if p.Total != 5 || p.TotalPages != 3 || len(p.Orders) != 2 || p.Page != 1 {
		t.Fatalf("halaman 1: total %d, halaman %d, isi %d", p.Total, p.TotalPages, len(p.Orders))
	}
	if p.Counts[domain.OrderCancelled] != 2 || p.Counts[domain.OrderPaid] != 1 || p.Counts[domain.OrderAwaitingPayment] != 2 {
		t.Fatalf("counts salah: %v", p.Counts)
	}
	// Menunggu pembayaran selalu di atas.
	if p.Orders[0].Status != domain.OrderAwaitingPayment || p.Orders[1].Status != domain.OrderAwaitingPayment {
		t.Fatalf("urutan halaman 1 salah: %+v", p.Orders)
	}
	seen := map[string]bool{}
	for page := 1; page <= p.TotalPages; page++ {
		var q pageBody
		buyer.get("/api/me/orders?pageSize=2&page="+itoa(page)).json(t, &q)
		for _, o := range q.Orders {
			if seen[o.ID] {
				t.Fatalf("order %s muncul di dua halaman", o.ID)
			}
			seen[o.ID] = true
		}
	}
	if len(seen) != 5 {
		t.Fatalf("seluruh halaman berisi %d order, harus 5", len(seen))
	}

	var f pageBody
	buyer.get("/api/me/orders?status=CANCELLED,PAID").json(t, &f)
	if f.Total != 3 || len(f.Counts) != 3 {
		t.Fatalf("filter dua status: total %d, counts %v", f.Total, f.Counts)
	}
	if r := buyer.get("/api/me/orders?status=BOHONG"); r.status != http.StatusBadRequest {
		t.Fatalf("status tidak dikenal harus 400, dapat %d", r.status)
	}
	if r := buyer.get("/api/me/orders?pageSize=101"); r.status != http.StatusBadRequest {
		t.Fatalf("pageSize di atas batas harus 400, dapat %d", r.status)
	}
	var beyond pageBody
	buyer.get("/api/me/orders?page=50").json(t, &beyond)
	if len(beyond.Orders) != 0 || beyond.Total != 5 {
		t.Fatalf("halaman di luar jangkauan harus kosong, dapat %d", len(beyond.Orders))
	}

	var none pageBody
	stranger.get("/api/me/orders").json(t, &none)
	if none.Total != 0 || len(none.Orders) != 0 {
		t.Fatalf("pembeli lain melihat %d order", none.Total)
	}
	if r := stranger.get("/api/orders/" + paidID); r.status != http.StatusNotFound {
		t.Fatalf("order milik orang lain harus 404, dapat %d", r.status)
	}

	org := e.session(ev.Org)
	var po pageBody
	org.get("/api/organizer/orders?eventId="+ev.ID+"&q="+url.QueryEscape(code)).json(t, &po)
	if po.Total != 1 || len(po.Orders) != 1 || po.Orders[0].ID != paidID {
		t.Fatalf("pencarian kode order: total %d", po.Total)
	}
	if po.Summary == nil || po.Summary.TicketsSold != 1 || po.Summary.Revenue != 75_000 {
		t.Fatalf("ringkasan pendapatan salah: %+v", po.Summary)
	}
	// Email yang dicari adalah kontak checkout bila ada, selain itu email akun.
	// Order lunas sudah checkout dengan pembeli@it.ztix.test, empat lainnya belum.
	var byEmail pageBody
	org.get("/api/organizer/orders?q="+url.QueryEscape(buyerUser.Email[:12])).json(t, &byEmail)
	if byEmail.Total != 4 {
		t.Fatalf("pencarian email akun pembeli: total %d, harus 4", byEmail.Total)
	}
	var byContact pageBody
	org.get("/api/organizer/orders?eventId="+ev.ID+"&q=PEMBELI%40IT").json(t, &byContact)
	if byContact.Total != 1 || byContact.Orders[0].ID != paidID {
		t.Fatalf("pencarian email kontak checkout (tanpa beda huruf besar): total %d", byContact.Total)
	}
	if r := org.get("/api/organizer/orders?eventId=" + other.ID); r.status != http.StatusNotFound {
		t.Fatalf("event penyelenggara lain harus 404, dapat %d", r.status)
	}
	if r := org.get("/api/organizer/orders?eventId=bukan-uuid"); r.status != http.StatusNotFound {
		t.Fatalf("eventId rusak harus 404, dapat %d", r.status)
	}
	if r := buyer.get("/api/organizer/orders"); r.status != http.StatusForbidden {
		t.Fatalf("pembeli tidak boleh membuka transaksi penyelenggara, dapat %d", r.status)
	}
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var b []byte
	for ; n > 0; n /= 10 {
		b = append([]byte{byte('0' + n%10)}, b...)
	}
	return string(b)
}
