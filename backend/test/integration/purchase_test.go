package integration

import (
	"context"
	"net/http"
	"testing"

	"ztix/internal/domain"
)

// buyTicket membeli satu kursi sampai lunas lewat webhook dan mengembalikan token QR-nya.
func buyTicket(t *testing.T, e *env, buyer *client, ev eventFixture) string {
	t.Helper()
	o, r := buyer.createOrder(ev.Seated, domain.Selection{SeatIDs: []string{ev.Seats[2]}})
	if r.status != http.StatusCreated {
		t.Fatalf("buat order: %d %s", r.status, r.body)
	}
	if r := buyer.checkout(o.ID); r.status != http.StatusOK {
		t.Fatalf("checkout: %d %s", r.status, r.body)
	}
	if r := e.webhook(webhookToken, webhookBody("payment.capture", o.Code, o.Total, "SUCCEEDED")); r.status != http.StatusOK {
		t.Fatalf("webhook: %d %s", r.status, r.body)
	}
	var tickets []struct {
		QRToken string `json:"qrToken"`
	}
	buyer.get("/api/me/tickets").json(t, &tickets)
	if len(tickets) == 0 {
		t.Fatal("tiket tidak terbit")
	}
	return tickets[0].QRToken
}

// UC-07, SEQ-22 s.d. SEQ-35: login lewat HTTP, hold dua kursi, checkout, lalu
// order hanya lunas lewat webhook yang lolos x-callback-token dan nominal.
func TestPurchaseFlowPaidOnlyThroughWebhook(t *testing.T) {
	e := newEnv(t)
	ev := e.publishedEvent(eventOpts{})
	u := e.user(domain.RoleBuyer)

	// Login lewat endpoint asli, termasuk cookie dan token CSRF.
	var sess struct {
		CSRFToken string `json:"csrfToken"`
	}
	login := e.anon().do(http.MethodPost, "/api/auth/login", map[string]string{"email": u.Email, "password": itPassword})
	if login.status != http.StatusOK {
		t.Fatalf("login: %d %s", login.status, login.body)
	}
	login.json(t, &sess)
	var cookie string
	for _, c := range (&http.Response{Header: login.header}).Cookies() {
		if c.Name == "ztix_session" {
			cookie = c.Value
			if !c.HttpOnly {
				t.Fatal("cookie session harus HttpOnly")
			}
		}
	}
	if cookie == "" || sess.CSRFToken == "" {
		t.Fatal("login tidak mengembalikan cookie session dan token CSRF")
	}
	buyer := &client{e: e, cookie: cookie, csrf: sess.CSRFToken, user: u}

	// Tanpa token CSRF, request yang mengubah data ditolak.
	noCSRF := &client{e: e, cookie: cookie}
	if _, r := noCSRF.createOrder(ev.Seated, domain.Selection{SeatIDs: ev.Seats[:2]}); r.status != http.StatusForbidden {
		t.Fatalf("tanpa CSRF harus 403, dapat %d", r.status)
	}

	o, r := buyer.createOrder(ev.Seated, domain.Selection{SeatIDs: ev.Seats[:2]})
	if r.status != http.StatusCreated {
		t.Fatalf("buat order: %d %s", r.status, r.body)
	}
	// Dua kursi VIP 250.000 + biaya layanan 5.000 per tiket, dihitung server.
	if o.Total != 2*250_000+2*5_000 || o.Status != domain.OrderAwaitingPayment {
		t.Fatalf("order salah: total %d status %s", o.Total, o.Status)
	}
	if r := buyer.checkout(o.ID); r.status != http.StatusOK {
		t.Fatalf("checkout: %d %s", r.status, r.body)
	}
	if r := buyer.checkout(o.ID); r.status != http.StatusOK || e.gateway.count() != 1 {
		t.Fatalf("checkout ulang harus idempoten tanpa charge baru: %d, charge %d", r.status, e.gateway.count())
	}

	status := func() domain.OrderStatus {
		return domain.OrderStatus(scalar[string](t, `SELECT status FROM orders WHERE id = $1`, o.ID))
	}
	// Token salah dan nominal salah tidak mengubah apa pun.
	if r := e.webhook("token-palsu", webhookBody("payment.capture", o.Code, o.Total, "SUCCEEDED")); r.status != http.StatusForbidden {
		t.Fatalf("token salah harus 403, dapat %d", r.status)
	}
	if r := e.webhook(webhookToken, webhookBody("payment.capture", o.Code, o.Total-1, "SUCCEEDED")); r.status != http.StatusBadRequest {
		t.Fatalf("nominal salah harus 400, dapat %d", r.status)
	}
	if s := status(); s != domain.OrderAwaitingPayment {
		t.Fatalf("order berubah menjadi %s sebelum webhook sah", s)
	}

	for i := 0; i < 2; i++ { // webhook kedua (retry Xendit) harus idempoten
		if r := e.webhook(webhookToken, webhookBody("payment.capture", o.Code, o.Total, "SUCCEEDED")); r.status != http.StatusOK {
			t.Fatalf("webhook sah ke-%d: %d %s", i+1, r.status, r.body)
		}
	}
	if s := status(); s != domain.OrderPaid {
		t.Fatalf("order harus PAID, dapat %s", s)
	}
	if n := scalar[int](t, `SELECT count(*) FROM tickets WHERE order_id = $1`, o.ID); n != 2 {
		t.Fatalf("tiket terbit %d, harus 2", n)
	}
	if n := scalar[int](t, `SELECT count(*) FROM seats WHERE id = ANY($1::uuid[]) AND status = 'SOLD'`, ev.Seats[:2]); n != 2 {
		t.Fatalf("kursi SOLD %d, harus 2", n)
	}
	if n := scalar[int](t, `SELECT count(*) FROM payment_notifications WHERE order_code = $1 AND NOT signature_valid`, o.Code); n != 1 {
		t.Fatalf("notifikasi dengan token salah harus tetap tercatat sebagai tidak sah, dapat %d", n)
	}

	var page struct {
		Orders []struct {
			Status domain.OrderStatus `json:"status"`
			Method *string            `json:"method"`
		} `json:"orders"`
	}
	buyer.get("/api/me/orders").json(t, &page)
	if len(page.Orders) != 1 || page.Orders[0].Status != domain.OrderPaid || page.Orders[0].Method == nil || *page.Orders[0].Method != "BCA_VA" {
		t.Fatalf("riwayat transaksi salah: %+v", page.Orders)
	}
}

// FR-12, AC-02: hold yang lewat waktu dilepas job hold expiry, lalu kursi bisa dibeli orang lain.
func TestHoldExpiryReleasesSeat(t *testing.T) {
	e := newEnv(t)
	ev := e.publishedEvent(eventOpts{})
	first := e.session(e.user(domain.RoleBuyer))
	second := e.session(e.user(domain.RoleBuyer))
	seat := ev.Seats[3]

	o, r := first.createOrder(ev.Seated, domain.Selection{SeatIDs: []string{seat}})
	if r.status != http.StatusCreated {
		t.Fatalf("buat order: %d %s", r.status, r.body)
	}
	if r := first.checkout(o.ID); r.status != http.StatusOK {
		t.Fatalf("checkout: %d %s", r.status, r.body)
	}
	if _, r := second.createOrder(ev.Seated, domain.Selection{SeatIDs: []string{seat}}); r.status != http.StatusConflict {
		t.Fatalf("kursi yang ditahan harus 409, dapat %d", r.status)
	}

	// Majukan waktu: anggap hold sudah habis semenit lalu.
	if _, err := testDB.Exec(`UPDATE orders SET hold_expires_at = now() - interval '1 minute' WHERE id = $1`, o.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := testDB.Exec(`UPDATE seats SET held_until = now() - interval '1 minute' WHERE id = $1`, seat); err != nil {
		t.Fatal(err)
	}
	if _, err := e.comps.Orders.ExpireDue(context.Background(), 100); err != nil {
		t.Fatalf("ExpireDue: %v", err)
	}
	if s := scalar[string](t, `SELECT status FROM orders WHERE id = $1`, o.ID); s != string(domain.OrderExpired) {
		t.Fatalf("order harus EXPIRED, dapat %s", s)
	}
	if s := scalar[string](t, `SELECT status FROM seats WHERE id = $1`, seat); s != "AVAILABLE" {
		t.Fatalf("kursi harus AVAILABLE, dapat %s", s)
	}
	if _, r := second.createOrder(ev.Seated, domain.Selection{SeatIDs: []string{seat}}); r.status != http.StatusCreated {
		t.Fatalf("pembeli kedua harus bisa menahan kursi yang dilepas: %d %s", r.status, r.body)
	}
	// Webhook lunas untuk order yang sudah kedaluwarsa tidak menerbitkan tiket ganda (T1).
	if r := e.webhook(webhookToken, webhookBody("payment.capture", o.Code, o.Total, "SUCCEEDED")); r.status != http.StatusOK {
		t.Fatalf("webhook telat: %d %s", r.status, r.body)
	}
	if s := scalar[string](t, `SELECT status FROM orders WHERE id = $1`, o.ID); s != string(domain.OrderNeedsRefund) {
		t.Fatalf("pembayaran telat untuk kursi yang sudah diambil harus NEEDS_REFUND, dapat %s", s)
	}
	if n := scalar[int](t, `SELECT count(*) FROM tickets WHERE order_id = $1`, o.ID); n != 0 {
		t.Fatalf("order NEEDS_REFUND tidak boleh punya tiket, dapat %d", n)
	}
}
