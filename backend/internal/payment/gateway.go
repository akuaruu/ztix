package payment

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
	"unicode"

	"ztix/internal/domain"
)

// GatewayClient = PaymentGatewayClient pada design class diagram.
type GatewayClient interface {
	Charge(ctx context.Context, req ChargeRequest) (ChargeResult, error)
}

type ChargeRequest struct {
	OrderCode     string
	CustomerName  string
	Amount        int64
	Method        domain.PaymentMethod
	ExpiryMinutes int
	OrderTime     time.Time
	// ReturnURL adalah halaman checkout ZTix. Dipakai e-wallet untuk kembali
	// setelah pembeli menyetujui atau membatalkan di aplikasinya.
	ReturnURL string
}

type ChargeResult struct {
	GatewayRef  string
	Instruction domain.PaymentInstruction
}

// ---------- Xendit Payments API v3 (api-version 2024-11-11) ----------
//
// Payload di bawah sudah dicocokkan dengan respons mode test Xendit:
//   - VA wajib channel_properties.display_name, dan menerima expires_at.
//   - QRIS menerima expires_at.
//   - ShopeePay wajib success_return_url. Batas waktunya diatur Xendit sendiri.
// Kartu tidak didukung karena v3 meminta nomor kartu mentah (card_details)
// dikirim lewat server kita, yang berarti ZTix masuk cakupan PCI DSS.

const (
	xenditAPIVersion = "2024-11-11"
	xenditBaseURL    = "https://api.xendit.co"
)

// ErrGatewayRejected menandai charge yang ditolak Xendit (4xx). Pesan aslinya
// hanya dicatat di log, tidak diteruskan ke pembeli.
var ErrGatewayRejected = errors.New("payment gateway menolak transaksi")

type channel struct {
	code      string
	bank      string // label bank untuk VA
	minAmount int64
	maxAmount int64
	expiry    bool // menerima channel_properties.expires_at
	redirect  bool // butuh success/failure_return_url
}

// Batas nominal dari halaman "Available payment methods" Xendit (Indonesia).
var channels = map[domain.PaymentMethod]channel{
	domain.MethodBCAVA:     {code: "BCA_VIRTUAL_ACCOUNT", bank: "BCA", minAmount: 10_000, maxAmount: 50_000_000, expiry: true},
	domain.MethodBNIVA:     {code: "BNI_VIRTUAL_ACCOUNT", bank: "BNI", minAmount: 1, maxAmount: 50_000_000, expiry: true},
	domain.MethodBRIVA:     {code: "BRI_VIRTUAL_ACCOUNT", bank: "BRI", minAmount: 1, maxAmount: 50_000_000, expiry: true},
	domain.MethodMandiriVA: {code: "MANDIRI_VIRTUAL_ACCOUNT", bank: "Mandiri", minAmount: 1, maxAmount: 50_000_000, expiry: true},
	domain.MethodQRIS:      {code: "QRIS", minAmount: 1, maxAmount: 10_000_000, expiry: true},
	domain.MethodShopeePay: {code: "SHOPEEPAY", minAmount: 1, maxAmount: 20_000_000, redirect: true},
}

// CheckAmount memeriksa batas nominal metode bayar sebelum memanggil gateway,
// agar pembeli langsung mendapat pesan yang jelas.
func CheckAmount(m domain.PaymentMethod, amount int64) error {
	ch, ok := channels[m]
	if !ok {
		return fmt.Errorf("%w: metode bayar tidak didukung", domain.ErrInvalidInput)
	}
	if amount < ch.minAmount || amount > ch.maxAmount {
		return fmt.Errorf("%w: total untuk metode ini harus antara Rp%d dan Rp%d", domain.ErrInvalidInput, ch.minAmount, ch.maxAmount)
	}
	return nil
}

type XenditClient struct {
	secretKey string
	baseURL   string
	http      *http.Client
}

func NewXenditClient(secretKey string) *XenditClient {
	return &XenditClient{
		secretKey: secretKey,
		baseURL:   xenditBaseURL,
		http: &http.Client{
			Timeout: 15 * time.Second,
			// Jangan ikuti redirect: header Authorization tidak boleh terkirim ke host lain.
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		},
	}
}

func (c *XenditClient) Charge(ctx context.Context, req ChargeRequest) (ChargeResult, error) {
	ch, ok := channels[req.Method]
	if !ok {
		return ChargeResult{}, fmt.Errorf("%w: metode %s", domain.ErrInvalidInput, req.Method)
	}
	if err := CheckAmount(req.Method, req.Amount); err != nil {
		return ChargeResult{}, err
	}

	// AS-05: kode bayar mati paling lambat saat hold habis.
	expiresAt := req.OrderTime.Add(time.Duration(req.ExpiryMinutes) * time.Minute).UTC().Truncate(time.Second)

	props := map[string]any{}
	if ch.bank != "" {
		props["display_name"] = displayName(req.CustomerName)
	}
	if ch.expiry {
		props["expires_at"] = expiresAt.Format(time.RFC3339)
	}
	if ch.redirect {
		if !isHTTPSURL(req.ReturnURL) && !isLocalURL(req.ReturnURL) {
			return ChargeResult{}, fmt.Errorf("return URL e-wallet tidak valid")
		}
		props["success_return_url"] = req.ReturnURL
		props["failure_return_url"] = req.ReturnURL
	}

	body := map[string]any{
		"reference_id":       req.OrderCode,
		"type":               "PAY",
		"country":            "ID",
		"currency":           "IDR",
		"request_amount":     req.Amount,
		"capture_method":     "AUTOMATIC",
		"channel_code":       ch.code,
		"channel_properties": props,
		"description":        "Tiket ZTix " + req.OrderCode,
	}
	payload, err := json.Marshal(body)
	if err != nil {
		return ChargeResult{}, fmt.Errorf("xendit marshal: %w", err)
	}

	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, c.baseURL+"/v3/payment_requests", bytes.NewReader(payload))
	if err != nil {
		return ChargeResult{}, err
	}
	httpReq.Header.Set("Accept", "application/json")
	httpReq.Header.Set("Content-Type", "application/json")
	httpReq.Header.Set("api-version", xenditAPIVersion)
	httpReq.SetBasicAuth(c.secretKey, "")

	resp, err := c.http.Do(httpReq)
	if err != nil {
		return ChargeResult{}, fmt.Errorf("xendit charge: %w", err)
	}
	defer resp.Body.Close()

	raw, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return ChargeResult{}, fmt.Errorf("xendit baca respons: %w", err)
	}

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		var e struct {
			ErrorCode string `json:"error_code"`
			Message   string `json:"message"`
		}
		_ = json.Unmarshal(raw, &e)
		return ChargeResult{}, fmt.Errorf("%w (HTTP %d, %s): %s", ErrGatewayRejected, resp.StatusCode, e.ErrorCode, e.Message)
	}

	var r struct {
		PaymentRequestID string `json:"payment_request_id"`
		ReferenceID      string `json:"reference_id"`
		Status           string `json:"status"`
		Actions          []struct {
			Type       string `json:"type"`
			Descriptor string `json:"descriptor"`
			Value      string `json:"value"`
		} `json:"actions"`
	}
	if err := json.Unmarshal(raw, &r); err != nil {
		return ChargeResult{}, fmt.Errorf("xendit: respons tidak terbaca (HTTP %d)", resp.StatusCode)
	}
	if r.PaymentRequestID == "" || r.ReferenceID != req.OrderCode {
		return ChargeResult{}, fmt.Errorf("xendit: respons tidak cocok dengan order %s", req.OrderCode)
	}
	if r.Status == "FAILED" || r.Status == "CANCELED" || r.Status == "EXPIRED" {
		return ChargeResult{}, fmt.Errorf("%w: status awal %s (ref %s)", ErrGatewayRejected, r.Status, r.PaymentRequestID)
	}

	ins := domain.PaymentInstruction{Method: req.Method, Amount: req.Amount, ExpiresAt: expiresAt}
	if ch.bank != "" {
		ins.Bank = ch.bank
	}
	for _, act := range r.Actions {
		switch act.Descriptor {
		case "VIRTUAL_ACCOUNT_NUMBER":
			ins.VANumber = act.Value
		case "QR_STRING":
			ins.QRString = act.Value
		case "WEB_URL", "DEEPLINK_URL":
			// WEB_URL diutamakan karena bisa dibuka di desktop maupun ponsel.
			if isHTTPSURL(act.Value) && (ins.PaymentURL == "" || act.Descriptor == "WEB_URL") {
				ins.PaymentURL = act.Value
			}
		}
	}
	// Untuk e-wallet, batas waktu di Xendit ditentukan Xendit sendiri. Instruksi
	// tetap memakai sisa hold agar hitung mundur sama; bayar telat ditangani T1.

	switch {
	case ch.bank != "" && ins.VANumber == "":
		return ChargeResult{}, fmt.Errorf("xendit: nomor VA tidak ada pada respons (ref %s)", r.PaymentRequestID)
	case req.Method == domain.MethodQRIS && ins.QRString == "":
		return ChargeResult{}, fmt.Errorf("xendit: QR string tidak ada pada respons (ref %s)", r.PaymentRequestID)
	case ch.redirect && ins.PaymentURL == "" && ins.QRString == "":
		return ChargeResult{}, fmt.Errorf("xendit: tautan e-wallet tidak ada pada respons (ref %s)", r.PaymentRequestID)
	}
	return ChargeResult{GatewayRef: r.PaymentRequestID, Instruction: ins}, nil
}

// displayName membuat nama VA yang diterima Xendit. Mode test Xendit menolak
// nilai di luar pola ^(?! )[a-zA-Z0-9 .,']+$ dan BCA membatasi 50 karakter,
// jadi hanya karakter ASCII itu yang dipertahankan, maksimal 40 karakter.
// Karakter lain (termasuk huruf beraksen) diganti spasi. Nama kosong diganti "ZTix".
func displayName(name string) string {
	const maxRunes = 40
	out := make([]byte, 0, maxRunes)
	for _, r := range name {
		if len(out) == maxRunes {
			break
		}
		switch {
		case r < unicode.MaxASCII && (r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '.' || r == ',' || r == '\''):
			out = append(out, byte(r))
		case len(out) > 0 && out[len(out)-1] != ' ':
			out = append(out, ' ')
		}
	}
	if s := strings.TrimSpace(string(out)); s != "" {
		return s
	}
	return "ZTix"
}

func isHTTPSURL(raw string) bool {
	u, err := url.Parse(raw)
	return err == nil && u.Scheme == "https" && u.Host != "" && u.User == nil
}

// isLocalURL mengizinkan return URL http://localhost saat development.
func isLocalURL(raw string) bool {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "http" || u.User != nil {
		return false
	}
	h := u.Hostname()
	return h == "localhost" || h == "127.0.0.1"
}
