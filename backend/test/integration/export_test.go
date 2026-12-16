package integration

import (
	"encoding/csv"
	"net/http"
	"strings"
	"testing"

	"ztix/internal/domain"
)

// FR-16, UC-15: data pembeli dan laporan penjualan diekspor ke CSV hanya untuk
// pemilik event, dengan sel berawalan rumus dinetralkan.
func TestExportCSV(t *testing.T) {
	e := newEnv(t)
	ev := e.publishedEvent(eventOpts{})
	buyer := e.session(e.user(domain.RoleBuyer))

	o, r := buyer.createOrder(ev.Seated, domain.Selection{SeatIDs: ev.Seats[:2]})
	if r.status != http.StatusCreated {
		t.Fatalf("buat order: %d %s", r.status, r.body)
	}
	// Nama pemesan sengaja diawali "=" untuk menguji CSV injection.
	if r := buyer.do(http.MethodPost, "/api/orders/"+o.ID+"/checkout", map[string]any{
		"contact": map[string]string{"name": "=SUM(1+1)", "email": "csv@it.ztix.test", "phone": "081234567890"},
		"method":  "BCA_VA",
	}); r.status != http.StatusOK {
		t.Fatalf("checkout: %d %s", r.status, r.body)
	}
	if r := e.webhook(webhookToken, webhookBody("payment.capture", o.Code, o.Total, "SUCCEEDED")); r.status != http.StatusOK {
		t.Fatalf("webhook: %d %s", r.status, r.body)
	}

	org := e.session(ev.Org)
	r = org.get("/api/organizer/events/" + ev.ID + "/export/tickets.csv")
	if r.status != http.StatusOK || !strings.HasPrefix(r.header.Get("Content-Type"), "text/csv") ||
		!strings.Contains(r.header.Get("Content-Disposition"), "attachment;") {
		t.Fatalf("ekspor pembeli: %d %v", r.status, r.header)
	}
	body := string(r.body)
	if !strings.HasPrefix(body, "\ufeff") {
		t.Fatal("CSV harus diawali BOM UTF-8")
	}
	rows, err := csv.NewReader(strings.NewReader(strings.TrimPrefix(body, "\ufeff"))).ReadAll()
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 3 || rows[0][0] != "Kode order" {
		t.Fatalf("harus header + 2 tiket, dapat %d baris: %v", len(rows), rows)
	}
	for _, row := range rows[1:] {
		if row[0] != o.Code || row[1] != "'=SUM(1+1)" || row[2] != "csv@it.ztix.test" || row[5] == "" ||
			row[7] != "Belum check-in" || row[8] == "" {
			t.Fatalf("baris tiket salah: %q", row)
		}
	}
	if strings.Contains(body, "081234567890") {
		t.Fatal("nomor WhatsApp pembeli tidak boleh ikut diekspor")
	}

	r = org.get("/api/organizer/events/" + ev.ID + "/export/sales.csv")
	sales, err := csv.NewReader(strings.NewReader(strings.TrimPrefix(string(r.body), "\ufeff"))).ReadAll()
	if r.status != http.StatusOK || err != nil {
		t.Fatalf("ekspor penjualan: %d %v", r.status, err)
	}
	total := sales[len(sales)-1]
	if total[0] != "Total" || total[3] != "2" {
		t.Fatalf("baris total harus mencatat 2 tiket terjual: %q", total)
	}

	// Penyelenggara lain dan pembeli tidak bisa mengunduh.
	other := e.session(e.user(domain.RoleOrganizer))
	if r := other.get("/api/organizer/events/" + ev.ID + "/export/tickets.csv"); r.status != http.StatusNotFound {
		t.Fatalf("penyelenggara lain harus 404, dapat %d", r.status)
	}
	if r := other.get("/api/organizer/events/" + ev.ID + "/export/sales.csv"); r.status != http.StatusNotFound {
		t.Fatalf("penyelenggara lain harus 404 untuk penjualan, dapat %d", r.status)
	}
	if r := buyer.get("/api/organizer/events/" + ev.ID + "/export/tickets.csv"); r.status != http.StatusForbidden {
		t.Fatalf("pembeli harus 403, dapat %d", r.status)
	}

	// Setiap unduhan pemilik tercatat di audit log, percobaan yang ditolak tidak.
	if n := scalar[int](t, `SELECT count(*) FROM audit_logs WHERE action IN ('export.tickets','export.sales') AND target = $1`, ev.ID); n != 2 {
		t.Fatalf("harus ada 2 audit ekspor, dapat %d", n)
	}
}
