package httpapi

import (
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"math/big"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"ztix/internal/config"
)

func TestGoogleStartCreatesStateNonceAndPKCE(t *testing.T) {
	api := &API{
		cfg: config.Config{
			GoogleOAuthClientID:     "client-id",
			GoogleOAuthClientSecret: "client-secret",
			GoogleOAuthRedirectURL:  "https://ztix.example/api/auth/google/callback",
			CookieSecure:            true,
		},
		google: newGoogleOAuth(&http.Client{Timeout: time.Second}),
	}
	req := httptest.NewRequest(http.MethodGet, "/api/auth/google/start?intent=register&next=%2Ftickets", nil)
	res := httptest.NewRecorder()
	api.googleStart(res, req)

	if res.Code != http.StatusFound {
		t.Fatalf("status = %d, want %d", res.Code, http.StatusFound)
	}
	location, err := url.Parse(res.Header().Get("Location"))
	if err != nil {
		t.Fatal(err)
	}
	query := location.Query()
	if location.Host != "accounts.google.com" || query.Get("client_id") != "client-id" ||
		query.Get("response_type") != "code" || query.Get("redirect_uri") != api.cfg.GoogleOAuthRedirectURL {
		t.Fatalf("redirect tujuan atau parameter OAuth salah: %s", location.Redacted())
	}
	cookies := res.Result().Cookies()
	if len(cookies) != 1 || cookies[0].Name != googleStateCookie || !cookies[0].HttpOnly ||
		!cookies[0].Secure || cookies[0].Path != "/api/auth/google" {
		t.Fatal("cookie state harus HttpOnly, Secure, dan dibatasi ke endpoint OAuth")
	}
	raw, err := base64.RawURLEncoding.DecodeString(cookies[0].Value)
	if err != nil {
		t.Fatal(err)
	}
	var state googleOAuthState
	if err := json.Unmarshal(raw, &state); err != nil {
		t.Fatal(err)
	}
	challenge := sha256.Sum256([]byte(state.Verifier))
	if state.Intent != "register" || state.ReturnTo != "/tickets" || state.State != query.Get("state") ||
		state.Nonce == "" || state.Nonce != query.Get("nonce") ||
		query.Get("code_challenge") != base64.RawURLEncoding.EncodeToString(challenge[:]) ||
		query.Get("code_challenge_method") != "S256" {
		t.Fatal("state, nonce, tujuan, atau PKCE tidak cocok")
	}
}

func TestGoogleIDTokenVerifierValidatesClaimsAndSignature(t *testing.T) {
	privateKey, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 3, 10, 12, 0, 0, 0, time.UTC)
	exponent := big.NewInt(int64(privateKey.PublicKey.E)).Bytes()
	keys := googleJWKSet{}
	keys.Keys = append(keys.Keys, struct {
		KeyID     string `json:"kid"`
		KeyType   string `json:"kty"`
		Algorithm string `json:"alg"`
		Use       string `json:"use"`
		Modulus   string `json:"n"`
		Exponent  string `json:"e"`
	}{
		KeyID: "test-key", KeyType: "RSA", Algorithm: "RS256", Use: "sig",
		Modulus:  base64.RawURLEncoding.EncodeToString(privateKey.PublicKey.N.Bytes()),
		Exponent: base64.RawURLEncoding.EncodeToString(exponent),
	})
	keyServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Cache-Control", "public, max-age=60")
		_ = json.NewEncoder(w).Encode(keys)
	}))
	defer keyServer.Close()

	verifier := &googleIDTokenVerifier{
		client: keyServer.Client(), keysURL: keyServer.URL, now: func() time.Time { return now },
	}
	valid := googleTestClaims{
		Issuer: "https://accounts.google.com", Audience: "client-id", ExpiresAt: now.Add(time.Hour).Unix(),
		IssuedAt: now.Unix(), Nonce: "nonce", Subject: "google-subject",
		Email: "buyer@example.com", EmailVerified: true, Name: "Pembeli",
	}
	token := signGoogleTestToken(t, privateKey, valid)
	claims, err := verifier.verify(t.Context(), token, "client-id", "nonce")
	if err != nil {
		t.Fatalf("token valid ditolak: %v", err)
	}
	if claims.Subject != valid.Subject || claims.Email != valid.Email || claims.Name != valid.Name {
		t.Fatalf("claims tidak terbaca sesuai: %+v", claims)
	}

	tests := []struct {
		name   string
		change func(*googleTestClaims)
	}{
		{name: "issuer", change: func(c *googleTestClaims) { c.Issuer = "https://attacker.example" }},
		{name: "audience", change: func(c *googleTestClaims) { c.Audience = "different-client" }},
		{name: "authorized party", change: func(c *googleTestClaims) { c.AuthorizedFor = "different-client" }},
		{name: "expired", change: func(c *googleTestClaims) { c.ExpiresAt = now.Unix() }},
		{name: "future issued", change: func(c *googleTestClaims) { c.IssuedAt = now.Add(time.Hour).Unix() }},
		{name: "old issued", change: func(c *googleTestClaims) { c.IssuedAt = now.Add(-3 * time.Hour).Unix() }},
		{name: "expiry before issue", change: func(c *googleTestClaims) { c.ExpiresAt = c.IssuedAt }},
		{name: "nonce", change: func(c *googleTestClaims) { c.Nonce = "other-nonce" }},
		{name: "unverified email", change: func(c *googleTestClaims) { c.EmailVerified = false }},
		{name: "missing subject", change: func(c *googleTestClaims) { c.Subject = "" }},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			claims := valid
			tt.change(&claims)
			if _, err := verifier.verify(t.Context(), signGoogleTestToken(t, privateKey, claims), "client-id", "nonce"); err == nil {
				t.Fatal("token dengan claim tidak valid diterima")
			}
		})
	}

	parts := strings.Split(token, ".")
	parts[2] = base64.RawURLEncoding.EncodeToString(make([]byte, privateKey.Size()))
	if _, err := verifier.verify(t.Context(), strings.Join(parts, "."), "client-id", "nonce"); err == nil {
		t.Fatal("token dengan tanda tangan salah diterima")
	}
}

type googleTestClaims struct {
	Issuer        string `json:"iss"`
	Audience      any    `json:"aud"`
	AuthorizedFor string `json:"azp,omitempty"`
	ExpiresAt     int64  `json:"exp"`
	IssuedAt      int64  `json:"iat"`
	Nonce         string `json:"nonce"`
	Subject       string `json:"sub"`
	Email         string `json:"email"`
	EmailVerified bool   `json:"email_verified"`
	Name          string `json:"name"`
}

func signGoogleTestToken(t *testing.T, privateKey *rsa.PrivateKey, claims googleTestClaims) string {
	t.Helper()
	header, err := json.Marshal(map[string]string{"alg": "RS256", "kid": "test-key"})
	if err != nil {
		t.Fatal(err)
	}
	payload, err := json.Marshal(claims)
	if err != nil {
		t.Fatal(err)
	}
	unsigned := base64.RawURLEncoding.EncodeToString(header) + "." + base64.RawURLEncoding.EncodeToString(payload)
	digest := sha256.Sum256([]byte(unsigned))
	signature, err := rsa.SignPKCS1v15(rand.Reader, privateKey, crypto.SHA256, digest[:])
	if err != nil {
		t.Fatal(err)
	}
	return unsigned + "." + base64.RawURLEncoding.EncodeToString(signature)
}

func TestSafeOAuthReturn(t *testing.T) {
	tests := []struct {
		input, want string
	}{
		{"/events/123?zone=vip", "/events/123?zone=vip"},
		{"", "/"},
		{"https://attacker.example/", "/"},
		{"//attacker.example/", "/"},
		{"/%2f%2fattacker.example", "/"},
		{"/%5c%5cattacker.example", "/"},
		{"/\\attacker.example", "/"},
	}
	for _, tt := range tests {
		if got := safeOAuthReturn(tt.input); got != tt.want {
			t.Errorf("safeOAuthReturn(%q) = %q, want %q", tt.input, got, tt.want)
		}
	}
}
