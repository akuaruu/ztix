package notification

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"
)

// WhatsAppConfig untuk WhatsApp Cloud API (Meta). E-ticket dikirim sebagai
// pesan template karena pembeli belum pernah membuka percakapan dengan nomor
// bisnis, dan Meta hanya mengizinkan pesan bebas di dalam jendela 24 jam
// setelah pengguna mengirim pesan.
//
// Template harus dibuat dan disetujui dulu di WhatsApp Manager dengan empat
// parameter isi, berurutan: nama pembeli, kode order, daftar tiket, dan tautan
// halaman Tiket Saya. Contoh isinya ada di docs/system-design/06-operasional.md.
type WhatsAppConfig struct {
	APIBase       string // https://graph.facebook.com/v22.0
	PhoneNumberID string // ID nomor pengirim dari Meta App, bukan nomor telepon
	AccessToken   string // token System User, secret
	Template      string
	Language      string        // kode bahasa template, misalnya id
	Timeout       time.Duration // bawaan 15 detik
	Client        *http.Client  // nil berarti klien bawaan dengan Timeout
}

// WhatsAppSender mengirim e-ticket lewat WhatsApp Cloud API tanpa dependency
// di luar standard library.
type WhatsAppSender struct {
	cfg      WhatsAppConfig
	endpoint string
	client   *http.Client
}

func NewWhatsAppSender(cfg WhatsAppConfig) (*WhatsAppSender, error) {
	if cfg.AccessToken == "" || cfg.PhoneNumberID == "" || cfg.Template == "" || cfg.Language == "" {
		return nil, errors.New("WhatsApp: token, Phone Number ID, template, dan bahasa wajib diisi")
	}
	base, err := url.Parse(strings.TrimRight(cfg.APIBase, "/"))
	if err != nil || base.Host == "" || (base.Scheme != "https" && base.Scheme != "http") {
		return nil, errors.New("WhatsApp: alamat API tidak valid")
	}
	if cfg.Timeout <= 0 {
		cfg.Timeout = 15 * time.Second
	}
	client := cfg.Client
	if client == nil {
		client = &http.Client{Timeout: cfg.Timeout}
	}
	return &WhatsAppSender{
		cfg:      cfg,
		endpoint: base.String() + "/" + url.PathEscape(cfg.PhoneNumberID) + "/messages",
		client:   client,
	}, nil
}

type waParam struct {
	Type string `json:"type"`
	Text string `json:"text"`
}

type waRequest struct {
	MessagingProduct string `json:"messaging_product"`
	RecipientType    string `json:"recipient_type"`
	To               string `json:"to"`
	Type             string `json:"type"`
	Template         struct {
		Name     string `json:"name"`
		Language struct {
			Code string `json:"code"`
		} `json:"language"`
		Components []struct {
			Type       string    `json:"type"`
			Parameters []waParam `json:"parameters"`
		} `json:"components"`
	} `json:"template"`
}

// SendNotice mengirim satu pesan template. Pesan galat tidak pernah memuat
// nomor tujuan, isi pesan, token, atau teks galat dari Meta, karena galat ini
// dicatat ke log; yang dibawa hanya status HTTP dan kode galat Meta.
func (w *WhatsAppSender) SendNotice(ctx context.Context, to string, n TicketNotice) error {
	phone, err := WhatsAppNumber(to)
	if err != nil {
		return err
	}
	var req waRequest
	req.MessagingProduct = "whatsapp"
	req.RecipientType = "individual"
	req.To = phone
	req.Type = "template"
	req.Template.Name = w.cfg.Template
	req.Template.Language.Code = w.cfg.Language
	req.Template.Components = []struct {
		Type       string    `json:"type"`
		Parameters []waParam `json:"parameters"`
	}{{Type: "body", Parameters: []waParam{
		{Type: "text", Text: templateParam(n.Name, 60)},
		{Type: "text", Text: templateParam(n.OrderCode, 40)},
		{Type: "text", Text: templateParam(n.Tickets, 700)},
		{Type: "text", Text: templateParam(n.URL, 200)},
	}}}
	body, err := json.Marshal(req)
	if err != nil {
		return err
	}

	ctx, cancel := context.WithTimeout(ctx, w.cfg.Timeout)
	defer cancel()
	hr, err := http.NewRequestWithContext(ctx, http.MethodPost, w.endpoint, bytes.NewReader(body))
	if err != nil {
		return errors.New("WhatsApp: permintaan tidak bisa dibuat")
	}
	hr.Header.Set("Authorization", "Bearer "+w.cfg.AccessToken)
	hr.Header.Set("Content-Type", "application/json")
	resp, err := w.client.Do(hr)
	if err != nil {
		// Galat dari net/http memuat URL endpoint (tanpa token), tidak memuat nomor.
		return fmt.Errorf("WhatsApp: tidak bisa terhubung ke Cloud API: %w", errors.Unwrap(err))
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
	if resp.StatusCode/100 == 2 {
		var ok struct {
			Messages []struct {
				ID string `json:"id"`
			} `json:"messages"`
		}
		if json.Unmarshal(raw, &ok) != nil || len(ok.Messages) == 0 {
			return errors.New("WhatsApp: balasan Cloud API tidak dikenali")
		}
		return nil
	}
	var e struct {
		Error struct {
			Code int `json:"code"`
		} `json:"error"`
	}
	_ = json.Unmarshal(raw, &e)
	return fmt.Errorf("WhatsApp: ditolak Cloud API (HTTP %d, kode %d)", resp.StatusCode, e.Error.Code)
}

var digitsRe = regexp.MustCompile(`^[0-9]+$`)

// WhatsAppNumber mengubah nomor yang diisi pembeli menjadi format Cloud API:
// kode negara dan nomor tanpa tanda plus. Nomor lokal Indonesia (08...) diubah
// menjadi 628.... Pesan galat tidak memuat nomornya.
func WhatsAppNumber(s string) (string, error) {
	s = strings.NewReplacer(" ", "", "-", "", "(", "", ")", "").Replace(strings.TrimSpace(s))
	plus := strings.HasPrefix(s, "+")
	s = strings.TrimPrefix(s, "+")
	if !digitsRe.MatchString(s) {
		return "", errors.New("WhatsApp: nomor tujuan tidak valid")
	}
	switch {
	case plus:
	case strings.HasPrefix(s, "0"):
		s = "62" + s[1:]
	case strings.HasPrefix(s, "8"):
		s = "62" + s
	}
	if len(s) < 10 || len(s) > 15 || strings.HasPrefix(s, "0") {
		return "", errors.New("WhatsApp: nomor tujuan tidak valid")
	}
	return s, nil
}

var spacesRe = regexp.MustCompile(`\s+`)

// templateParam menyesuaikan teks dengan aturan parameter template Meta: tidak
// boleh kosong, tidak boleh berisi baris baru atau tab, dan tidak boleh lebih
// dari empat spasi berurutan. Teks yang terlalu panjang dipotong.
func templateParam(s string, max int) string {
	s = strings.TrimSpace(spacesRe.ReplaceAllString(s, " "))
	if s == "" {
		return "-"
	}
	if utf8.RuneCountInString(s) > max {
		r := []rune(s)
		s = string(r[:max-1]) + "…"
	}
	return s
}
