package notification

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"ztix/internal/domain"
)

// waServer meniru endpoint /{phone-number-id}/messages di WhatsApp Cloud API.
type waServer struct {
	*httptest.Server
	path, auth string
	got        waRequest
	status     int
	reply      string
}

func newWAServer(t *testing.T) *waServer {
	s := &waServer{status: http.StatusOK, reply: `{"messaging_product":"whatsapp","messages":[{"id":"wamid.X"}]}`}
	s.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s.path, s.auth = r.URL.Path, r.Header.Get("Authorization")
		b, _ := io.ReadAll(r.Body)
		if err := json.Unmarshal(b, &s.got); err != nil {
			t.Errorf("body bukan JSON: %v", err)
		}
		w.WriteHeader(s.status)
		_, _ = io.WriteString(w, s.reply)
	}))
	t.Cleanup(s.Close)
	return s
}

func newWASender(t *testing.T, base string) *WhatsAppSender {
	t.Helper()
	w, err := NewWhatsAppSender(WhatsAppConfig{APIBase: base + "/v22.0", PhoneNumberID: "1065403522",
		AccessToken: "EAAG-token-rahasia", Template: "ztix_eticket", Language: "id"})
	if err != nil {
		t.Fatal(err)
	}
	return w
}

// FR-13: e-ticket dikirim sebagai template dengan empat parameter, nomor lokal
// diubah ke format internasional, dan QR tidak ikut terkirim.
func TestWhatsAppSenderSendsTemplate(t *testing.T) {
	srv := newWAServer(t)
	w := newWASender(t, srv.URL)
	o := domain.Order{Code: "ZTX-ABC123", BuyerName: "Sinta\nPutri", BuyerPhone: "0812-3456-7890"}
	tickets := []domain.Ticket{
		{ZoneName: "Tribun A", SeatLabel: "A5", QRToken: "qr-rahasia-1"},
		{ZoneName: "Tribun A", SeatLabel: "A6", QRToken: "qr-rahasia-2"},
	}
	if err := w.SendNotice(context.Background(), o.BuyerPhone, Notice(o, tickets, "https://ztix.test/tickets")); err != nil {
		t.Fatal(err)
	}
	if srv.path != "/v22.0/1065403522/messages" || srv.auth != "Bearer EAAG-token-rahasia" {
		t.Fatalf("endpoint atau header salah: %s %q", srv.path, srv.auth)
	}
	g := srv.got
	if g.MessagingProduct != "whatsapp" || g.Type != "template" || g.To != "6281234567890" ||
		g.Template.Name != "ztix_eticket" || g.Template.Language.Code != "id" {
		t.Fatalf("payload salah: %+v", g)
	}
	if len(g.Template.Components) != 1 || len(g.Template.Components[0].Parameters) != 4 {
		t.Fatalf("template harus berisi empat parameter isi: %+v", g.Template.Components)
	}
	p := g.Template.Components[0].Parameters
	want := []string{"Sinta Putri", "ZTX-ABC123", "Tribun A kursi A5, Tribun A kursi A6", "https://ztix.test/tickets"}
	for i := range want {
		if p[i].Type != "text" || p[i].Text != want[i] {
			t.Fatalf("parameter %d = %+v, ingin %q", i+1, p[i], want[i])
		}
	}
	raw, _ := json.Marshal(g)
	if strings.Contains(string(raw), "qr-rahasia") {
		t.Fatal("QR tiket tidak boleh ikut terkirim lewat WhatsApp")
	}
}

// Galat dari Cloud API dicatat ke log, jadi tidak boleh membawa nomor, token,
// atau teks galat Meta. Yang dibawa hanya status HTTP dan kode galat.
func TestWhatsAppSenderErrorsHideSecrets(t *testing.T) {
	srv := newWAServer(t)
	w := newWASender(t, srv.URL)
	srv.status = http.StatusBadRequest
	srv.reply = `{"error":{"message":"Recipient 6281234567890 not in allowed list","code":131030}}`
	err := w.SendNotice(context.Background(), "081234567890", TicketNotice{OrderCode: "ZTX-1"})
	if err == nil || !strings.Contains(err.Error(), "131030") || !strings.Contains(err.Error(), "400") {
		t.Fatalf("galat harus menyebut status dan kode Meta, dapat %v", err)
	}
	for _, leak := range []string{"6281234567890", "081234567890", "EAAG", "allowed list"} {
		if strings.Contains(err.Error(), leak) {
			t.Fatalf("galat membocorkan %q: %v", leak, err)
		}
	}

	srv.status, srv.reply = http.StatusOK, `{}`
	if err := w.SendNotice(context.Background(), "081234567890", TicketNotice{}); err == nil {
		t.Fatal("balasan 200 tanpa id pesan harus dianggap gagal")
	}
	if err := w.SendNotice(context.Background(), "nomor-palsu", TicketNotice{}); err == nil || strings.Contains(err.Error(), "nomor-palsu") {
		t.Fatalf("nomor tidak valid harus ditolak tanpa disebut, dapat %v", err)
	}
}

func TestWhatsAppNumber(t *testing.T) {
	cases := map[string]string{
		"081234567890":      "6281234567890",
		"+6281234567890":    "6281234567890",
		"6281234567890":     "6281234567890",
		"81234567890":       "6281234567890",
		"+65 9123 4567":     "6591234567",
		"0812 3456 7890":    "6281234567890",
		"(021) 555-1234":    "62215551234",
		"12345":             "",
		"0812abc":           "",
		"+00000000000":      "",
		"1234567890123456":  "",
		"62812345678901234": "",
	}
	for in, want := range cases {
		got, err := WhatsAppNumber(in)
		if want == "" {
			if err == nil {
				t.Errorf("%q harus ditolak, dapat %q", in, got)
			}
			continue
		}
		if err != nil || got != want {
			t.Errorf("%q = %q %v, ingin %q", in, got, err, want)
		}
	}
}

func TestTemplateParam(t *testing.T) {
	if got := templateParam("  a\tb\n\nc      d  ", 50); got != "a b c d" {
		t.Fatalf("spasi, tab, dan baris baru harus dirapikan, dapat %q", got)
	}
	if got := templateParam("   ", 50); got != "-" {
		t.Fatalf("parameter kosong ditolak Meta, harus diganti, dapat %q", got)
	}
	if got := templateParam(strings.Repeat("é", 20), 10); len([]rune(got)) != 10 || !strings.HasSuffix(got, "…") {
		t.Fatalf("teks panjang harus dipotong per karakter, dapat %q", got)
	}
}

func TestNewWhatsAppSenderRejectsIncompleteConfig(t *testing.T) {
	if _, err := NewWhatsAppSender(WhatsAppConfig{APIBase: "https://graph.facebook.com/v22.0", PhoneNumberID: "1"}); err == nil {
		t.Fatal("tanpa token harus ditolak")
	}
	if _, err := NewWhatsAppSender(WhatsAppConfig{APIBase: "ftp://x", PhoneNumberID: "1", AccessToken: "t",
		Template: "a", Language: "id"}); err == nil {
		t.Fatal("skema selain http/https harus ditolak")
	}
}
