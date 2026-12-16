package httpapi

import (
	"encoding/csv"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"ztix/internal/domain"
	"ztix/internal/monitor"
)

// ---------- Ekspor CSV (FR-16, UC-15) ----------

// wib dipakai untuk kolom waktu di CSV. Zona tetap UTC+7 dipakai agar binary
// tidak bergantung pada database zona waktu di server.
var wib = time.FixedZone("WIB", 7*60*60)

// csvSafe mencegah CSV injection: sel yang diawali =, +, -, @, tab, atau CR
// bisa dijalankan sebagai rumus oleh Excel atau Google Sheets, padahal nama dan
// email pembeli berasal dari input pengguna. Sel seperti itu diberi awalan '.
func csvSafe(s string) string {
	if s != "" && strings.ContainsRune("=+-@\t\r", rune(s[0])) {
		return "'" + s
	}
	return s
}

func csvTime(t *time.Time) string {
	if t == nil {
		return ""
	}
	return t.In(wib).Format("2006-01-02 15:04:05")
}

// startCSV menulis header unduhan dan BOM UTF-8 agar Excel membaca huruf
// non-ASCII dengan benar. Dipanggil setelah kepemilikan event dicek, sehingga
// event milik orang lain tetap dijawab 404 biasa.
func startCSV(w http.ResponseWriter, filename string, header []string) *csv.Writer {
	h := w.Header()
	h.Set("Content-Type", "text/csv; charset=utf-8")
	h.Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s"`, filename))
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte("\xef\xbb\xbf"))
	cw := csv.NewWriter(w)
	_ = cw.Write(header)
	return cw
}

func exportName(eventID, kind string) string {
	return fmt.Sprintf("ztix-%s-%s-%s.csv", eventID[:8], kind, time.Now().In(wib).Format("20060102"))
}

var seatClassLabel = map[domain.SeatClass]string{domain.SeatRegular: "Reguler", domain.SeatVIP: "VIP"}

var ticketStatusLabel = map[string]string{"ACTIVE": "Belum check-in", "USED": "Sudah check-in"}

// exportTickets: satu baris per tiket terbit (data pembeli).
func (a *API) exportTickets(w http.ResponseWriter, r *http.Request) {
	eventID := r.PathValue("id")
	if !isUUID(eventID) {
		a.fail(w, r, domain.ErrNotFound)
		return
	}
	u, _ := userFrom(r.Context())
	if err := a.monitor.BeginExport(r.Context(), u.ID, eventID, monitor.ExportKindTickets); err != nil {
		a.fail(w, r, err)
		return
	}
	cw := startCSV(w, exportName(eventID, "pembeli"), []string{
		"Kode order", "Nama pemesan", "Email pemesan", "Zona", "Kursi", "Kelas",
		"Harga tiket (Rp)", "Status tiket", "Waktu bayar (WIB)", "Waktu check-in (WIB)",
	})
	err := a.monitor.ExportTickets(r.Context(), u.ID, eventID, func(t monitor.TicketExportRow) error {
		class := seatClassLabel[t.SeatClass]
		if t.SeatLabel == "" {
			class = "Berdiri"
		}
		status := ticketStatusLabel[t.Status]
		if status == "" {
			status = t.Status
		}
		return cw.Write([]string{
			csvSafe(t.OrderCode), csvSafe(t.BuyerName), csvSafe(t.BuyerEmail), csvSafe(t.ZoneName),
			csvSafe(t.SeatLabel), class, strconv.FormatInt(t.Price, 10), status,
			csvTime(t.PaidAt), csvTime(t.CheckedInAt),
		})
	})
	cw.Flush()
	if err == nil {
		err = cw.Error()
	}
	if err != nil {
		// Header sudah terkirim, jadi galat hanya bisa dicatat. Berkas yang
		// terpotong terlihat dari jumlah baris yang kurang.
		a.log.Error("ekspor data pembeli terhenti", "event", eventID, "err", err)
	}
}

// exportSales: ringkasan penjualan per zona ditambah baris total.
func (a *API) exportSales(w http.ResponseWriter, r *http.Request) {
	eventID := r.PathValue("id")
	if !isUUID(eventID) {
		a.fail(w, r, domain.ErrNotFound)
		return
	}
	u, _ := userFrom(r.Context())
	if err := a.monitor.BeginExport(r.Context(), u.ID, eventID, monitor.ExportKindSales); err != nil {
		a.fail(w, r, err)
		return
	}
	stats, err := a.events.Stats(r.Context(), u.ID, eventID)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	cw := startCSV(w, exportName(eventID, "penjualan"), []string{
		"Zona", "Jenis", "Kapasitas", "Terjual", "Ditahan", "Sisa", "Pendapatan (Rp, tanpa biaya layanan)",
	})
	var capTotal, soldTotal, heldTotal int
	var revenue int64
	for _, s := range stats {
		kind := "Kursi"
		if s.Type == domain.ZoneStanding {
			kind = "Berdiri"
		}
		_ = cw.Write([]string{csvSafe(s.ZoneName), kind, strconv.Itoa(s.Capacity), strconv.Itoa(s.Sold),
			strconv.Itoa(s.Held), strconv.Itoa(max(s.Capacity-s.Sold-s.Held, 0)), strconv.FormatInt(s.Revenue, 10)})
		capTotal, soldTotal, heldTotal, revenue = capTotal+s.Capacity, soldTotal+s.Sold, heldTotal+s.Held, revenue+s.Revenue
	}
	_ = cw.Write([]string{"Total", "", strconv.Itoa(capTotal), strconv.Itoa(soldTotal), strconv.Itoa(heldTotal),
		strconv.Itoa(max(capTotal-soldTotal-heldTotal, 0)), strconv.FormatInt(revenue, 10)})
	cw.Flush()
	if err := cw.Error(); err != nil {
		a.log.Error("ekspor penjualan terhenti", "event", eventID, "err", err)
	}
}
