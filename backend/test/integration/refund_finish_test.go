package integration

import (
	"context"
	"net/http"
	"testing"
	"time"

	"ztix/internal/admin"
	"ztix/internal/domain"
	"ztix/internal/idgen"
)

// needsRefundOrder membuat order NEEDS_REFUND lewat jalur yang sama dengan
// produksi: hold habis, kursi diambil pembeli lain, lalu webhook lunas telat.
func (e *env) needsRefundOrder(ev eventFixture, seat string) (orderBody, *client) {
	e.t.Helper()
	first := e.session(e.user(domain.RoleBuyer))
	second := e.session(e.user(domain.RoleBuyer))
	o, r := first.createOrder(ev.Seated, domain.Selection{SeatIDs: []string{seat}})
	if r.status != http.StatusCreated {
		e.t.Fatalf("buat order: %d %s", r.status, r.body)
	}
	if r := first.checkout(o.ID); r.status != http.StatusOK {
		e.t.Fatalf("checkout: %d %s", r.status, r.body)
	}
	if _, err := testDB.Exec(`UPDATE orders SET hold_expires_at = now() - interval '1 minute' WHERE id = $1`, o.ID); err != nil {
		e.t.Fatal(err)
	}
	if _, err := testDB.Exec(`UPDATE seats SET held_until = now() - interval '1 minute' WHERE id = $1`, seat); err != nil {
		e.t.Fatal(err)
	}
	if _, r := second.createOrder(ev.Seated, domain.Selection{SeatIDs: []string{seat}}); r.status != http.StatusCreated {
		e.t.Fatalf("pembeli kedua: %d %s", r.status, r.body)
	}
	if r := e.webhook(webhookToken, webhookBody("payment.capture", o.Code, o.Total, "SUCCEEDED")); r.status != http.StatusOK {
		e.t.Fatalf("webhook telat: %d %s", r.status, r.body)
	}
	if s := scalar[string](e.t, `SELECT status FROM orders WHERE id = $1`, o.ID); s != string(domain.OrderNeedsRefund) {
		e.t.Fatalf("order harus NEEDS_REFUND, dapat %s", s)
	}
	return o, first
}

// T1, W-03, UC-16: admin menandai order Perlu Refund sebagai sudah direfund
// dengan nomor referensi. Aksinya idempoten, tercatat di audit log, dan
// webhook lunas yang dikirim ulang tidak menghidupkan order itu lagi.
func TestMarkRefundedFlow(t *testing.T) {
	e := newEnv(t)
	ev := e.publishedEvent(eventOpts{})
	o, buyer := e.needsRefundOrder(ev, ev.Seats[0])
	adm := e.session(e.user(domain.RoleAdmin))
	path := "/api/admin/orders/" + o.ID + "/refunded"

	var queue []admin.RefundOrder
	adm.get("/api/admin/orders?status=NEEDS_REFUND").json(t, &queue)
	if !containsCode(queue, o.Code) {
		t.Fatalf("order harus ada di antrean Perlu Refund: %+v", queue)
	}

	if r := buyer.do(http.MethodPost, path, map[string]any{"reference": "rfd-it-001"}); r.status != http.StatusForbidden {
		t.Fatalf("pembeli tidak boleh menandai refund, dapat %d", r.status)
	}
	if r := adm.do(http.MethodPost, path, map[string]any{"reference": " "}); r.status != http.StatusBadRequest {
		t.Fatalf("referensi kosong harus 400, dapat %d", r.status)
	}
	if r := adm.do(http.MethodPost, "/api/admin/orders/bukan-uuid/refunded", map[string]any{"reference": "rfd-it-001"}); r.status != http.StatusNotFound {
		t.Fatalf("ID bukan UUID harus 404, dapat %d", r.status)
	}
	if r := adm.do(http.MethodPost, "/api/admin/orders/"+idgen.UUID()+"/refunded", map[string]any{"reference": "rfd-it-001"}); r.status != http.StatusNotFound {
		t.Fatalf("order yang tidak ada harus 404, dapat %d", r.status)
	}
	pending, _ := e.session(e.user(domain.RoleBuyer)).createOrder(ev.Standing, domain.Selection{Quantity: 1})
	if r := adm.do(http.MethodPost, "/api/admin/orders/"+pending.ID+"/refunded", map[string]any{"reference": "rfd-it-001"}); r.status != http.StatusConflict {
		t.Fatalf("order yang bukan Perlu Refund harus 409, dapat %d %s", r.status, r.body)
	}

	if r := adm.do(http.MethodPost, path, map[string]any{"reference": "  rfd-it-001 "}); r.status != http.StatusNoContent {
		t.Fatalf("tandai refund: %d %s", r.status, r.body)
	}
	if s := scalar[string](t, `SELECT status || '|' || refund_ref || '|' || (refunded_at IS NOT NULL)::text FROM orders WHERE id = $1`, o.ID); s != "REFUNDED|rfd-it-001|true" {
		t.Fatalf("order harus REFUNDED dengan referensi dan waktu refund, dapat %s", s)
	}
	if r := adm.do(http.MethodPost, path, map[string]any{"reference": "rfd-lain"}); r.status != http.StatusNoContent {
		t.Fatalf("penandaan ulang harus 204, dapat %d", r.status)
	}
	if ref := scalar[string](t, `SELECT refund_ref FROM orders WHERE id = $1`, o.ID); ref != "rfd-it-001" {
		t.Fatalf("penandaan ulang tidak boleh menimpa referensi, dapat %s", ref)
	}
	if n := scalar[int](t, `SELECT count(*) FROM audit_logs WHERE action = 'order.refunded' AND target = $1`, o.ID); n != 1 {
		t.Fatalf("tepat satu audit log harus tercatat, dapat %d", n)
	}

	adm.get("/api/admin/orders?status=NEEDS_REFUND").json(t, &queue)
	if containsCode(queue, o.Code) {
		t.Fatal("order yang sudah direfund harus keluar dari antrean Perlu Refund")
	}
	adm.get("/api/admin/orders?status=REFUNDED").json(t, &queue)
	if !containsCode(queue, o.Code) {
		t.Fatalf("order harus ada di daftar Sudah Direfund: %+v", queue)
	}
	for _, q := range queue {
		if q.Code == o.Code && (q.RefundRef != "rfd-it-001" || q.RefundedAt == nil || q.Status != domain.OrderRefunded) {
			t.Fatalf("daftar Sudah Direfund harus memuat referensi dan waktu: %+v", q)
		}
	}
	if r := adm.get("/api/admin/orders?status=PAID"); r.status != http.StatusBadRequest {
		t.Fatalf("status selain refund harus 400, dapat %d", r.status)
	}

	// Webhook lunas yang dikirim ulang Xendit tidak boleh menahan ulang kursi.
	if r := e.webhook(webhookToken, webhookBody("payment.capture", o.Code, o.Total, "SUCCEEDED")); r.status != http.StatusOK {
		t.Fatalf("webhook ulang: %d %s", r.status, r.body)
	}
	if s := scalar[string](t, `SELECT status FROM orders WHERE id = $1`, o.ID); s != string(domain.OrderRefunded) {
		t.Fatalf("order REFUNDED tidak boleh berubah karena webhook ulang, dapat %s", s)
	}
	if n := scalar[int](t, `SELECT count(*) FROM tickets WHERE order_id = $1`, o.ID); n != 0 {
		t.Fatalf("order REFUNDED tidak boleh punya tiket, dapat %d", n)
	}

	// Pembeli melihat status Sudah Direfund di riwayat transaksinya.
	var page struct {
		Orders []struct {
			Code   string             `json:"code"`
			Status domain.OrderStatus `json:"status"`
		} `json:"orders"`
	}
	if r := buyer.get("/api/me/orders?status=REFUNDED"); r.status != http.StatusOK {
		t.Fatalf("filter REFUNDED di riwayat pembeli: %d %s", r.status, r.body)
	} else {
		r.json(t, &page)
	}
	if len(page.Orders) != 1 || page.Orders[0].Code != o.Code || page.Orders[0].Status != domain.OrderRefunded {
		t.Fatalf("riwayat pembeli harus menampilkan order REFUNDED: %+v", page.Orders)
	}
}

func containsCode(list []admin.RefundOrder, code string) bool {
	for _, o := range list {
		if o.Code == code {
			return true
		}
	}
	return false
}

// PRD pertanyaan terbuka 4: event tayang otomatis menjadi Selesai setelah
// start_at + EVENT_FINISH_AFTER. Event Selesai langsung hilang dari publik
// (walau detailnya sempat di-cache) dan dari daftar event petugas, perubahan
// tercatat di audit log, dan event yang belum lewat tidak tersentuh.
func TestEventFinishDue(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	done := e.publishedEvent(eventOpts{})
	recent := e.publishedEvent(eventOpts{})
	staffUser := e.user(domain.RoleCheckInStaff)
	if err := e.events.AddStaff(ctx, done.Org.ID, done.ID, staffUser.Email); err != nil {
		t.Fatal(err)
	}
	staff := e.session(staffUser)
	buyer := e.session(e.user(domain.RoleBuyer))

	// Anggap event pertama mulai 25 jam lalu dan event kedua 23 jam lalu.
	for id, ago := range map[string]string{done.ID: "25 hours", recent.ID: "23 hours"} {
		if _, err := testDB.Exec(`UPDATE events SET sales_start = now() - interval '30 days',
			sales_end = now() - interval '2 days', start_at = now() - $2::interval WHERE id = $1`, id, ago); err != nil {
			t.Fatal(err)
		}
	}
	if r := buyer.get("/api/events/" + done.ID); r.status != http.StatusOK {
		t.Fatalf("detail event sebelum selesai: %d", r.status) // sekaligus mengisi cache
	}
	if !staffSees(t, staff, done.ID) {
		t.Fatal("petugas harus melihat event sebelum selesai")
	}

	n, err := e.comps.Events.FinishDue(ctx, 24*time.Hour, 100)
	if err != nil || n < 1 {
		t.Fatalf("FinishDue: %d %v", n, err)
	}
	if s := scalar[string](t, `SELECT status FROM events WHERE id = $1`, done.ID); s != string(domain.EventFinished) {
		t.Fatalf("event yang mulai 25 jam lalu harus FINISHED, dapat %s", s)
	}
	if s := scalar[string](t, `SELECT status FROM events WHERE id = $1`, recent.ID); s != string(domain.EventPublished) {
		t.Fatalf("event yang mulai 23 jam lalu belum boleh selesai, dapat %s", s)
	}
	if r := buyer.get("/api/events/" + done.ID); r.status != http.StatusNotFound {
		t.Fatalf("event Selesai harus langsung 404 walau sempat di-cache, dapat %d", r.status)
	}
	if staffSees(t, staff, done.ID) {
		t.Fatal("event Selesai harus hilang dari daftar event petugas")
	}
	if _, r := buyer.createOrder(done.Standing, domain.Selection{Quantity: 1}); r.status == http.StatusCreated {
		t.Fatal("event Selesai tidak boleh bisa dibeli")
	}

	if _, err := e.comps.Events.FinishDue(ctx, 24*time.Hour, 100); err != nil {
		t.Fatal(err)
	}
	if c := scalar[int](t, `SELECT count(*) FROM audit_logs WHERE action = 'event.finish' AND target = $1`, done.ID); c != 1 {
		t.Fatalf("tepat satu audit log event.finish, dapat %d", c)
	}

	var finished []admin.EventSummary
	e.session(e.user(domain.RoleAdmin)).get("/api/admin/events?status=FINISHED").json(t, &finished)
	found := false
	for _, ev := range finished {
		found = found || ev.ID == done.ID
	}
	if !found {
		t.Fatal("admin harus bisa melihat event Selesai")
	}
}

func staffSees(t *testing.T, c *client, eventID string) bool {
	t.Helper()
	r := c.get("/api/checkin/events")
	if r.status != http.StatusOK {
		t.Fatalf("daftar event petugas: %d %s", r.status, r.body)
	}
	var list []struct {
		ID string `json:"id"`
	}
	r.json(t, &list)
	for _, ev := range list {
		if ev.ID == eventID {
			return true
		}
	}
	return false
}
