package payment

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"ztix/internal/domain"
)

// stubXendit meniru respons /v3/payment_requests. Bentuk respons dan aturan
// validasinya diambil dari uji langsung ke mode test Xendit (Desember 2026):
// VA tanpa display_name dan ShopeePay tanpa success_return_url ditolak 400.
func stubXendit(t *testing.T, seen *map[string]any) *httptest.Server {
	t.Helper()
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v3/payment_requests" || r.Method != http.MethodPost {
			http.NotFound(w, r)
			return
		}
		if r.Header.Get("api-version") != xenditAPIVersion {
			t.Errorf("api-version = %q", r.Header.Get("api-version"))
		}
		if user, pass, ok := r.BasicAuth(); !ok || user != "xnd_development_test" || pass != "" {
			t.Errorf("basic auth salah")
		}
		var body map[string]any
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Error(err)
			w.WriteHeader(400)
			return
		}
		*seen = body
		props, _ := body["channel_properties"].(map[string]any)
		code := body["channel_code"].(string)
		action := map[string]any{"type": "PRESENT_TO_CUSTOMER"}
		switch code {
		case "BCA_VIRTUAL_ACCOUNT", "BNI_VIRTUAL_ACCOUNT", "BRI_VIRTUAL_ACCOUNT", "MANDIRI_VIRTUAL_ACCOUNT":
			if props["display_name"] == nil {
				w.WriteHeader(400)
				_, _ = w.Write([]byte(`{"error_code":"API_VALIDATION_ERROR","message":"channel_properties must have required property 'display_name'"}`))
				return
			}
			action["descriptor"], action["value"] = "VIRTUAL_ACCOUNT_NUMBER", "381659999029680"
		case "QRIS":
			action["descriptor"], action["value"] = "QR_STRING", "some-random-qr-string"
		case "SHOPEEPAY":
			if props["success_return_url"] == nil {
				w.WriteHeader(400)
				return
			}
			action = map[string]any{"type": "REDIRECT_CUSTOMER", "descriptor": "DEEPLINK_URL", "value": "https://ewallet-mock-connector.xendit.co/v1/x"}
		}
		w.WriteHeader(201)
		_ = json.NewEncoder(w).Encode(map[string]any{
			"payment_request_id": "pr-123", "reference_id": body["reference_id"],
			"status": "REQUIRES_ACTION", "actions": []any{action},
		})
	}))
}

func newTestClient(url string) *XenditClient {
	c := NewXenditClient("xnd_development_test")
	c.baseURL = url
	return c
}

func TestXenditChargeAllMethods(t *testing.T) {
	var seen map[string]any
	srv := stubXendit(t, &seen)
	defer srv.Close()
	c := newTestClient(srv.URL)
	now := time.Date(2026, 12, 14, 4, 0, 0, 0, time.UTC)

	cases := []struct {
		method  domain.PaymentMethod
		channel string
		check   func(domain.PaymentInstruction) bool
	}{
		{domain.MethodBCAVA, "BCA_VIRTUAL_ACCOUNT", func(i domain.PaymentInstruction) bool { return i.VANumber != "" && i.Bank == "BCA" }},
		{domain.MethodBNIVA, "BNI_VIRTUAL_ACCOUNT", func(i domain.PaymentInstruction) bool { return i.VANumber != "" && i.Bank == "BNI" }},
		{domain.MethodBRIVA, "BRI_VIRTUAL_ACCOUNT", func(i domain.PaymentInstruction) bool { return i.VANumber != "" && i.Bank == "BRI" }},
		{domain.MethodMandiriVA, "MANDIRI_VIRTUAL_ACCOUNT", func(i domain.PaymentInstruction) bool { return i.VANumber != "" }},
		{domain.MethodQRIS, "QRIS", func(i domain.PaymentInstruction) bool { return i.QRString != "" }},
		{domain.MethodShopeePay, "SHOPEEPAY", func(i domain.PaymentInstruction) bool { return i.PaymentURL != "" }},
	}
	for _, tc := range cases {
		res, err := c.Charge(context.Background(), ChargeRequest{
			OrderCode: "ZTX-20261214-ABC123", CustomerName: "Budi <script>Santoso", Amount: 150_000,
			Method: tc.method, ExpiryMinutes: 12, OrderTime: now, ReturnURL: "https://ztix.example/orders/o1",
		})
		if err != nil {
			t.Fatalf("%s: %v", tc.method, err)
		}
		if seen["channel_code"] != tc.channel || seen["currency"] != "IDR" || seen["request_amount"] != float64(150_000) {
			t.Fatalf("%s: payload salah %v", tc.method, seen)
		}
		props := seen["channel_properties"].(map[string]any)
		if tc.method != domain.MethodShopeePay && props["expires_at"] != "2026-12-14T04:12:00Z" {
			t.Fatalf("%s: expires_at = %v (AS-05)", tc.method, props["expires_at"])
		}
		if name, ok := props["display_name"]; ok && name != "Budi script Santoso" { // "<" dan ">" dibuang
			t.Fatalf("%s: display_name tidak disanitasi: %v", tc.method, name)
		}
		if res.GatewayRef != "pr-123" || !tc.check(res.Instruction) {
			t.Fatalf("%s: instruksi salah %+v", tc.method, res.Instruction)
		}
	}
}

func TestXenditChargeRejectsUnknownMethodAndLimits(t *testing.T) {
	c := newTestClient("http://127.0.0.1:1") // tidak boleh dipanggil
	if _, err := c.Charge(context.Background(), ChargeRequest{Method: "VISA", Amount: 50_000}); !errors.Is(err, domain.ErrInvalidInput) {
		t.Fatalf("metode kartu harus ditolak, dapat %v", err)
	}
	if _, err := c.Charge(context.Background(), ChargeRequest{Method: domain.MethodBCAVA, Amount: 9_999}); !errors.Is(err, domain.ErrInvalidInput) {
		t.Fatalf("BCA VA di bawah minimum harus ditolak, dapat %v", err)
	}
}

func TestXenditChargeErrorIsWrapped(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(401)
		_, _ = w.Write([]byte(`{"error_code":"INVALID_API_KEY","message":"x"}`))
	}))
	defer srv.Close()
	_, err := newTestClient(srv.URL).Charge(context.Background(), ChargeRequest{
		OrderCode: "ZTX-1", Method: domain.MethodQRIS, Amount: 10_000, ExpiryMinutes: 10, OrderTime: time.Now(),
	})
	if !errors.Is(err, ErrGatewayRejected) {
		t.Fatalf("harus ErrGatewayRejected, dapat %v", err)
	}
}

func TestXenditChargeRejectsMismatchedReference(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(201)
		_, _ = w.Write([]byte(`{"payment_request_id":"pr-1","reference_id":"ORDER-LAIN","status":"REQUIRES_ACTION","actions":[{"descriptor":"QR_STRING","value":"q"}]}`))
	}))
	defer srv.Close()
	_, err := newTestClient(srv.URL).Charge(context.Background(), ChargeRequest{
		OrderCode: "ZTX-1", Method: domain.MethodQRIS, Amount: 10_000, ExpiryMinutes: 10, OrderTime: time.Now(),
	})
	if err == nil {
		t.Fatal("respons untuk order lain harus ditolak")
	}
}

func TestXenditDoesNotFollowRedirect(t *testing.T) {
	leaked := false
	evil := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "" {
			leaked = true
		}
	}))
	defer evil.Close()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, evil.URL+"/v3/payment_requests", http.StatusTemporaryRedirect)
	}))
	defer srv.Close()
	_, err := newTestClient(srv.URL).Charge(context.Background(), ChargeRequest{
		OrderCode: "ZTX-1", Method: domain.MethodQRIS, Amount: 10_000, ExpiryMinutes: 10, OrderTime: time.Now(),
	})
	if err == nil || leaked {
		t.Fatalf("redirect tidak boleh diikuti (err=%v, leaked=%v)", err, leaked)
	}
}

// Setiap metode yang valid di domain harus punya channel Xendit, dan sebaliknya.
func TestChannelsMatchDomain(t *testing.T) {
	for m := range channels {
		if !m.Valid() {
			t.Errorf("channel %s tidak dikenal domain", m)
		}
	}
	for _, m := range []domain.PaymentMethod{domain.MethodBCAVA, domain.MethodBNIVA, domain.MethodBRIVA,
		domain.MethodMandiriVA, domain.MethodQRIS, domain.MethodShopeePay} {
		if _, ok := channels[m]; !ok {
			t.Errorf("metode %s tidak punya channel Xendit", m)
		}
	}
}

func TestDisplayName(t *testing.T) {
	cases := map[string]string{
		"  Budi   Santoso ":    "Budi Santoso",
		"":                     "ZTix",
		"<>!!":                 "ZTix",
		"Siti Nur'aini, S.Kom": "Siti Nur'aini, S.Kom",
		"Zoë Ñoño":             "Zo o o",
		"A very long name that definitely exceeds forty chars": "A very long name that definitely exceeds",
	}
	for in, want := range cases {
		if got := displayName(in); got != want {
			t.Errorf("displayName(%q) = %q, ingin %q", in, got, want)
		}
	}
}
