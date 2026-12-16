package httpapi

import (
	"context"
	"crypto"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/big"
	"net/http"
	"net/mail"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"ztix/internal/config"
	"ztix/internal/domain"
	"ztix/internal/idgen"
)

const (
	googleAuthorizeURL = "https://accounts.google.com/o/oauth2/v2/auth"
	googleTokenURL     = "https://oauth2.googleapis.com/token"
	googleKeysURL      = "https://www.googleapis.com/oauth2/v3/certs"
	googleStateCookie  = "ztix_google_oauth"
	googleStateTTL     = 10 * time.Minute
)

type googleOAuthState struct {
	State    string `json:"state"`
	Nonce    string `json:"nonce"`
	Verifier string `json:"verifier"`
	Intent   string `json:"intent"`
	ReturnTo string `json:"returnTo"`
}

type googleOAuth struct {
	client   *http.Client
	verifier *googleIDTokenVerifier
}

func newGoogleOAuth(client *http.Client) *googleOAuth {
	return &googleOAuth{
		client:   client,
		verifier: &googleIDTokenVerifier{client: client, keysURL: googleKeysURL, now: time.Now},
	}
}

func (a *API) googleStart(w http.ResponseWriter, r *http.Request) {
	intent := r.URL.Query().Get("intent")
	if intent != "register" {
		intent = "login"
	}
	if a.cfg.GoogleOAuthClientID == "" || a.cfg.GoogleOAuthClientSecret == "" {
		http.Redirect(w, r, googleResultURL(intent, "google_unavailable"), http.StatusSeeOther)
		return
	}

	state := googleOAuthState{
		State: idgen.Token(32), Nonce: idgen.Token(32), Verifier: idgen.Token(32),
		Intent: intent, ReturnTo: safeOAuthReturn(r.URL.Query().Get("next")),
	}
	encoded, err := json.Marshal(state)
	if err != nil {
		a.log.Error("siapkan login Google gagal")
		http.Redirect(w, r, googleResultURL(intent, "google_failed"), http.StatusSeeOther)
		return
	}
	http.SetCookie(w, &http.Cookie{
		Name: googleStateCookie, Value: base64.RawURLEncoding.EncodeToString(encoded),
		Path: "/api/auth/google", Expires: time.Now().Add(googleStateTTL), MaxAge: int(googleStateTTL.Seconds()),
		HttpOnly: true, Secure: a.cfg.CookieSecure, SameSite: http.SameSiteLaxMode,
	})

	challenge := sha256.Sum256([]byte(state.Verifier))
	redirectURL, err := url.Parse(googleAuthorizeURL)
	if err != nil {
		http.Redirect(w, r, googleResultURL(intent, "google_failed"), http.StatusSeeOther)
		return
	}
	query := redirectURL.Query()
	query.Set("client_id", a.cfg.GoogleOAuthClientID)
	query.Set("redirect_uri", a.cfg.GoogleOAuthRedirectURL)
	query.Set("response_type", "code")
	query.Set("scope", "openid email profile")
	query.Set("state", state.State)
	query.Set("nonce", state.Nonce)
	query.Set("code_challenge", base64.RawURLEncoding.EncodeToString(challenge[:]))
	query.Set("code_challenge_method", "S256")
	redirectURL.RawQuery = query.Encode()
	http.Redirect(w, r, redirectURL.String(), http.StatusFound)
}

func (a *API) googleCallback(w http.ResponseWriter, r *http.Request) {
	cookie, cookieErr := r.Cookie(googleStateCookie)
	http.SetCookie(w, &http.Cookie{
		Name: googleStateCookie, Value: "", Path: "/api/auth/google", MaxAge: -1,
		HttpOnly: true, Secure: a.cfg.CookieSecure, SameSite: http.SameSiteLaxMode,
	})
	if cookieErr != nil || a.cfg.GoogleOAuthClientID == "" || a.cfg.GoogleOAuthClientSecret == "" {
		http.Redirect(w, r, googleResultURL("login", "google_failed"), http.StatusSeeOther)
		return
	}
	rawState, err := base64.RawURLEncoding.DecodeString(cookie.Value)
	var state googleOAuthState
	if err != nil || json.Unmarshal(rawState, &state) != nil || (state.Intent != "login" && state.Intent != "register") {
		http.Redirect(w, r, googleResultURL("login", "google_failed"), http.StatusSeeOther)
		return
	}
	intent := state.Intent
	queryState := r.URL.Query().Get("state")
	if queryState == "" || subtle.ConstantTimeCompare([]byte(queryState), []byte(state.State)) != 1 {
		http.Redirect(w, r, googleResultURL(intent, "google_failed"), http.StatusSeeOther)
		return
	}
	if r.URL.Query().Get("error") != "" {
		http.Redirect(w, r, googleResultURL(intent, "google_cancelled"), http.StatusSeeOther)
		return
	}
	code := r.URL.Query().Get("code")
	if code == "" {
		http.Redirect(w, r, googleResultURL(intent, "google_failed"), http.StatusSeeOther)
		return
	}

	idToken, err := a.google.exchangeCode(r.Context(), a.cfg, code, state.Verifier)
	if err != nil {
		a.log.Warn("pertukaran kode login Google gagal")
		http.Redirect(w, r, googleResultURL(intent, "google_failed"), http.StatusSeeOther)
		return
	}
	claims, err := a.google.verifier.verify(r.Context(), idToken, a.cfg.GoogleOAuthClientID, state.Nonce)
	if err != nil {
		a.log.Warn("verifikasi identitas Google gagal")
		http.Redirect(w, r, googleResultURL(intent, "google_failed"), http.StatusSeeOther)
		return
	}
	session, err := a.auth.LoginWithGoogle(r.Context(), claims.Subject, claims.Email, claims.Name, intent == "register")
	if err != nil {
		code := "google_failed"
		if errors.Is(err, domain.ErrInvalidCredentials) || errors.Is(err, domain.ErrEmailTaken) {
			code = "google_account_unavailable"
		}
		http.Redirect(w, r, googleResultURL(intent, code), http.StatusSeeOther)
		return
	}

	a.setSessionCookie(w, session)
	http.Redirect(w, r, safeOAuthReturn(state.ReturnTo), http.StatusSeeOther)
}

func (g *googleOAuth) exchangeCode(ctx context.Context, cfg config.Config, code, verifier string) (string, error) {
	form := url.Values{
		"code":          {code},
		"client_id":     {cfg.GoogleOAuthClientID},
		"client_secret": {cfg.GoogleOAuthClientSecret},
		"redirect_uri":  {cfg.GoogleOAuthRedirectURL},
		"grant_type":    {"authorization_code"},
		"code_verifier": {verifier},
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, googleTokenURL, strings.NewReader(form.Encode()))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	res, err := g.client.Do(req)
	if err != nil {
		return "", err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return "", fmt.Errorf("Google token endpoint returned %d", res.StatusCode)
	}
	var response struct {
		IDToken string `json:"id_token"`
	}
	if err := json.NewDecoder(io.LimitReader(res.Body, 1<<20)).Decode(&response); err != nil {
		return "", err
	}
	if response.IDToken == "" {
		return "", errors.New("Google token response missing id_token")
	}
	return response.IDToken, nil
}

func googleResultURL(intent, result string) string {
	if intent != "register" {
		intent = "login"
	}
	q := url.Values{"o": {intent}, "error": {result}}
	return "/auth?" + q.Encode()
}

func safeOAuthReturn(value string) string {
	if value == "" || !strings.HasPrefix(value, "/") || strings.HasPrefix(value, "//") || strings.Contains(value, "\\") {
		return "/"
	}
	parsed, err := url.Parse(value)
	if err != nil || parsed.IsAbs() || parsed.Host != "" || !strings.HasPrefix(parsed.Path, "/") ||
		strings.HasPrefix(parsed.Path, "//") || strings.Contains(parsed.Path, "\\") {
		return "/"
	}
	return parsed.RequestURI()
}

type googleIDTokenVerifier struct {
	client  *http.Client
	keysURL string
	now     func() time.Time
	mu      sync.Mutex
	keys    map[string]*rsa.PublicKey
	expires time.Time
}

type googleIDClaims struct {
	Issuer        string          `json:"iss"`
	Audience      json.RawMessage `json:"aud"`
	AuthorizedFor string          `json:"azp"`
	ExpiresAt     int64           `json:"exp"`
	IssuedAt      int64           `json:"iat"`
	Nonce         string          `json:"nonce"`
	Subject       string          `json:"sub"`
	Email         string          `json:"email"`
	EmailVerified bool            `json:"email_verified"`
	Name          string          `json:"name"`
}

type googleJWKSet struct {
	Keys []struct {
		KeyID     string `json:"kid"`
		KeyType   string `json:"kty"`
		Algorithm string `json:"alg"`
		Use       string `json:"use"`
		Modulus   string `json:"n"`
		Exponent  string `json:"e"`
	} `json:"keys"`
}

func (v *googleIDTokenVerifier) verify(ctx context.Context, token, audience, nonce string) (googleIDClaims, error) {
	var claims googleIDClaims
	parts := strings.Split(token, ".")
	if len(parts) != 3 {
		return claims, errors.New("invalid ID token")
	}
	headerBytes, err := base64.RawURLEncoding.DecodeString(parts[0])
	if err != nil {
		return claims, errors.New("invalid ID token header")
	}
	var header struct {
		Algorithm string `json:"alg"`
		KeyID     string `json:"kid"`
	}
	if err := json.Unmarshal(headerBytes, &header); err != nil || header.Algorithm != "RS256" || header.KeyID == "" {
		return claims, errors.New("unsupported ID token header")
	}
	signature, err := base64.RawURLEncoding.DecodeString(parts[2])
	if err != nil {
		return claims, errors.New("invalid ID token signature")
	}
	publicKey, err := v.key(ctx, header.KeyID)
	if err != nil {
		return claims, err
	}
	digest := sha256.Sum256([]byte(parts[0] + "." + parts[1]))
	if err := rsa.VerifyPKCS1v15(publicKey, crypto.SHA256, digest[:], signature); err != nil {
		return claims, errors.New("invalid ID token signature")
	}
	payload, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil || json.Unmarshal(payload, &claims) != nil {
		return claims, errors.New("invalid ID token claims")
	}
	now := v.now()
	if claims.Issuer != "https://accounts.google.com" && claims.Issuer != "accounts.google.com" {
		return claims, errors.New("invalid ID token issuer")
	}
	if !googleAudienceMatches(claims.Audience, audience) ||
		(claims.AuthorizedFor != "" && claims.AuthorizedFor != audience) ||
		(lenAudience(claims.Audience) > 1 && claims.AuthorizedFor != audience) {
		return claims, errors.New("invalid ID token audience")
	}
	if claims.ExpiresAt <= now.Unix() || claims.IssuedAt > now.Add(5*time.Minute).Unix() ||
		claims.IssuedAt < now.Add(-2*time.Hour).Unix() || claims.IssuedAt == 0 ||
		claims.ExpiresAt <= claims.IssuedAt ||
		claims.ExpiresAt-claims.IssuedAt > int64(2*time.Hour/time.Second) {
		return claims, errors.New("expired or future ID token")
	}
	if claims.Subject == "" || nonce == "" || subtle.ConstantTimeCompare([]byte(claims.Nonce), []byte(nonce)) != 1 {
		return claims, errors.New("invalid ID token nonce or subject")
	}
	parsedEmail, err := mail.ParseAddress(claims.Email)
	if err != nil || parsedEmail.Address != claims.Email || !claims.EmailVerified {
		return claims, errors.New("Google email is not verified")
	}
	return claims, nil
}

func googleAudienceMatches(raw json.RawMessage, expected string) bool {
	var single string
	if json.Unmarshal(raw, &single) == nil {
		return single == expected
	}
	var multiple []string
	if json.Unmarshal(raw, &multiple) != nil {
		return false
	}
	for _, audience := range multiple {
		if audience == expected {
			return true
		}
	}
	return false
}

func lenAudience(raw json.RawMessage) int {
	var single string
	if json.Unmarshal(raw, &single) == nil {
		return 1
	}
	var multiple []string
	if json.Unmarshal(raw, &multiple) != nil {
		return 0
	}
	return len(multiple)
}

func (v *googleIDTokenVerifier) key(ctx context.Context, keyID string) (*rsa.PublicKey, error) {
	v.mu.Lock()
	defer v.mu.Unlock()
	if v.now().Before(v.expires) {
		if key, ok := v.keys[keyID]; ok {
			return key, nil
		}
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, v.keysURL, nil)
	if err != nil {
		return nil, err
	}
	res, err := v.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("Google key endpoint returned %d", res.StatusCode)
	}
	var keySet googleJWKSet
	if err := json.NewDecoder(io.LimitReader(res.Body, 1<<20)).Decode(&keySet); err != nil {
		return nil, err
	}
	keys := make(map[string]*rsa.PublicKey, len(keySet.Keys))
	for _, jwk := range keySet.Keys {
		if jwk.KeyType != "RSA" || (jwk.Algorithm != "" && jwk.Algorithm != "RS256") || (jwk.Use != "" && jwk.Use != "sig") {
			continue
		}
		modulus, errN := base64.RawURLEncoding.DecodeString(jwk.Modulus)
		exponent, errE := base64.RawURLEncoding.DecodeString(jwk.Exponent)
		if errN != nil || errE != nil || jwk.KeyID == "" {
			continue
		}
		e := new(big.Int).SetBytes(exponent)
		if !e.IsInt64() || e.Int64() < 3 || e.Int64()%2 == 0 {
			continue
		}
		n := new(big.Int).SetBytes(modulus)
		if n.BitLen() < 2048 {
			continue
		}
		keys[jwk.KeyID] = &rsa.PublicKey{N: n, E: int(e.Int64())}
	}
	maxAge := 5 * time.Minute
	for _, directive := range strings.Split(res.Header.Get("Cache-Control"), ",") {
		name, value, ok := strings.Cut(strings.TrimSpace(directive), "=")
		if ok && strings.EqualFold(name, "max-age") {
			if seconds, err := strconv.Atoi(value); err == nil && seconds > 0 {
				maxAge = time.Duration(seconds) * time.Second
			}
		}
	}
	v.keys = keys
	v.expires = v.now().Add(maxAge)
	if key := keys[keyID]; key != nil {
		return key, nil
	}
	return nil, errors.New("Google signing key not found")
}
