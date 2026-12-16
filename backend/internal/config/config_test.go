package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const testWebhookToken = "0123456789abcdef0123456789abcdef0123"

func setConfigEnv(t *testing.T) {
	t.Helper()
	t.Setenv("APP_ENV", "development")
	t.Setenv("HTTP_ADDR", ":8080")
	t.Setenv("DATABASE_URL", "postgres://localhost/ztix")
	t.Setenv("PUBLIC_BASE_URL", "http://localhost:8080")
	t.Setenv("COOKIE_SECURE", "false")
	t.Setenv("GOOGLE_OAUTH_CLIENT_ID", "test-client")
	t.Setenv("GOOGLE_OAUTH_CLIENT_SECRET", "test-secret")
	t.Setenv("GOOGLE_OAUTH_REDIRECT_URL", "")
	t.Setenv("SESSION_TTL", "")
	t.Setenv("SERVICE_FEE_FLAT", "")
	t.Setenv("HOLD_SWEEP_INTERVAL", "")
	t.Setenv("XENDIT_SECRET_KEY", "xnd_development_dummy")
	t.Setenv("XENDIT_SERVER_KEY", "")
	t.Setenv("XENDIT_WEBHOOK_TOKEN", testWebhookToken)
	t.Setenv("TRUSTED_PROXY_HEADER", "")
	for _, k := range []string{"SUPABASE_S3_ENDPOINT", "SUPABASE_S3_REGION", "SUPABASE_ACCESS_KEY_ID",
		"SUPABASE_SECRET_ACCESS_KEY", "SUPABASE_BANNER_BUCKET", "SUPABASE_VENUE_MAP_BUCKET",
		"SMTP_HOST", "SMTP_PORT", "SMTP_USERNAME", "SMTP_PASSWORD", "SMTP_FROM", "REDIS_URL", "REDIS_KEY_PREFIX",
		"WHATSAPP_API_BASE", "WHATSAPP_PHONE_NUMBER_ID", "WHATSAPP_ACCESS_TOKEN", "WHATSAPP_TEMPLATE",
		"WHATSAPP_TEMPLATE_LANG", "EVENT_FINISH_AFTER"} {
		t.Setenv(k, "")
	}
}

func TestStorageConfig(t *testing.T) {
	setConfigEnv(t)
	cfg, err := Load()
	if err != nil || cfg.Storage.Enabled() {
		t.Fatalf("tanpa variabel Supabase, storage harus mati tanpa error: enabled=%v err=%v", cfg.Storage.Enabled(), err)
	}

	t.Setenv("SUPABASE_S3_ENDPOINT", "https://abc.storage.supabase.co/storage/v1/s3")
	t.Setenv("SUPABASE_ACCESS_KEY_ID", "id")
	t.Setenv("SUPABASE_SECRET_ACCESS_KEY", "secret")
	if _, err := Load(); err == nil || !strings.Contains(err.Error(), "SUPABASE_S3_REGION") {
		t.Fatalf("region kosong harus ditolak, dapat %v", err)
	}
	t.Setenv("SUPABASE_S3_REGION", "ap-northeast-1")
	cfg, err = Load()
	if err != nil {
		t.Fatal(err)
	}
	s := cfg.Storage
	if !s.Enabled() || s.Endpoint != "https://abc.storage.supabase.co/storage/v1/s3" || s.Region != "ap-northeast-1" ||
		s.BannerBucket != "event-banner" || s.VenueMapBucket != "event-denah" {
		t.Fatalf("konfigurasi storage salah: %+v", s)
	}

	t.Setenv("SUPABASE_S3_ENDPOINT", "http://abc.storage.supabase.co/storage/v1/s3")
	if _, err := Load(); err == nil || !strings.Contains(err.Error(), "HTTPS") {
		t.Fatalf("endpoint HTTP non-lokal harus ditolak, dapat %v", err)
	}
	t.Setenv("SUPABASE_S3_ENDPOINT", "https://abc.storage.supabase.co/storage/v1/s3")
	t.Setenv("SUPABASE_SECRET_ACCESS_KEY", "")
	if _, err := Load(); err == nil {
		t.Fatal("secret kosong harus ditolak")
	}
}

// FR-13: SMTP opsional, tetapi bila diisi harus lengkap dan aman.
func TestMailConfig(t *testing.T) {
	setConfigEnv(t)
	cfg, err := Load()
	if err != nil || cfg.Mail.Enabled() {
		t.Fatalf("tanpa SMTP_HOST email harus mati tanpa error: %+v %v", cfg.Mail, err)
	}

	t.Setenv("SMTP_FROM", "ZTix <tiket@ztix.test>")
	if _, err := Load(); err == nil || !strings.Contains(err.Error(), "SMTP_HOST") {
		t.Fatalf("SMTP_FROM tanpa host harus ditolak, dapat %v", err)
	}
	t.Setenv("SMTP_HOST", "smtp.ztix.test")
	cfg, err = Load()
	if err != nil || cfg.Mail.Port != 587 || cfg.Mail.AllowPlain {
		t.Fatalf("bawaan port 587 dan wajib TLS: %+v %v", cfg.Mail, err)
	}

	bad := map[string][2]string{
		"port bukan angka":      {"SMTP_PORT", "abc"},
		"port di luar rentang":  {"SMTP_PORT", "70000"},
		"pengirim bukan alamat": {"SMTP_FROM", "ZTix"},
		"username tanpa sandi":  {"SMTP_USERNAME", "user"},
	}
	for name, kv := range bad {
		t.Run(name, func(t *testing.T) {
			t.Setenv(kv[0], kv[1])
			if _, err := Load(); err == nil {
				t.Fatalf("%s harus ditolak", name)
			}
		})
	}

	// Mailpit di localhost boleh tanpa TLS hanya di luar production.
	t.Setenv("SMTP_HOST", "localhost")
	t.Setenv("SMTP_PORT", "1025")
	if cfg, err := Load(); err != nil || !cfg.Mail.AllowPlain {
		t.Fatalf("localhost development boleh tanpa TLS: %+v %v", cfg.Mail, err)
	}
	setProduction(t)
	if cfg, err := Load(); err != nil || cfg.Mail.AllowPlain {
		t.Fatalf("production tidak boleh mengirim tanpa TLS: %+v %v", cfg.Mail, err)
	}
}

func TestRedisConfig(t *testing.T) {
	setConfigEnv(t)
	cfg, err := Load()
	if err != nil || cfg.Redis.Enabled() {
		t.Fatalf("tanpa REDIS_URL cache harus mati tanpa error: %+v %v", cfg.Redis, err)
	}

	t.Setenv("REDIS_URL", "redis://localhost:6379/0")
	cfg, err = Load()
	if err != nil || !cfg.Redis.Enabled() || cfg.Redis.KeyPrefix != "ztix:" || cfg.Redis.RequireTLS {
		t.Fatalf("Redis lokal development harus diterima: %+v %v", cfg.Redis, err)
	}

	for name, v := range map[string]string{
		"skema salah": "http://localhost:6379",
		"tanpa host":  "redis:///0",
		"bukan URL":   "::::",
	} {
		t.Run(name, func(t *testing.T) {
			t.Setenv("REDIS_URL", v)
			if _, err := Load(); err == nil {
				t.Fatalf("%s harus ditolak", name)
			}
		})
	}
	t.Setenv("REDIS_URL", "redis://localhost:6379/0")
	t.Setenv("REDIS_KEY_PREFIX", "ada spasi:")
	if _, err := Load(); err == nil {
		t.Fatal("prefix berspasi harus ditolak")
	}
	t.Setenv("REDIS_KEY_PREFIX", "")

	// Production: Redis di luar localhost wajib TLS, dan pesan galat tidak
	// boleh memuat password dari URL.
	setProduction(t)
	t.Setenv("REDIS_URL", "redis://default:rahasia-redis@cache.contoh.id:6379/0")
	if _, err := Load(); err == nil || strings.Contains(err.Error(), "rahasia-redis") {
		t.Fatalf("redis:// di production harus ditolak tanpa membocorkan password, dapat %v", err)
	}
	t.Setenv("REDIS_URL", "rediss://default:rahasia-redis@cache.contoh.id:6380/0")
	if cfg, err := Load(); err != nil || !cfg.Redis.RequireTLS {
		t.Fatalf("rediss:// di production harus diterima dengan TLS wajib: %+v %v", cfg.Redis, err)
	}
	t.Setenv("REDIS_URL", "redis://127.0.0.1:6379/0")
	if cfg, err := Load(); err != nil || cfg.Redis.RequireTLS {
		t.Fatalf("Redis di localhost boleh tanpa TLS: %+v %v", cfg.Redis, err)
	}
}

func TestWhatsAppConfig(t *testing.T) {
	setConfigEnv(t)
	cfg, err := Load()
	if err != nil || cfg.WhatsApp.Enabled() {
		t.Fatalf("tanpa WHATSAPP_* pengiriman WhatsApp harus mati tanpa error: %+v %v", cfg.WhatsApp.Enabled(), err)
	}

	t.Setenv("WHATSAPP_ACCESS_TOKEN", "EAAG-rahasia-wa")
	if _, err := Load(); err == nil || strings.Contains(err.Error(), "rahasia-wa") {
		t.Fatalf("token tanpa Phone Number ID harus ditolak tanpa membocorkan token, dapat %v", err)
	}
	t.Setenv("WHATSAPP_PHONE_NUMBER_ID", "+62812345678")
	if _, err := Load(); err == nil {
		t.Fatal("nomor telepon di WHATSAPP_PHONE_NUMBER_ID harus ditolak")
	}
	t.Setenv("WHATSAPP_PHONE_NUMBER_ID", "106540352242922")
	cfg, err = Load()
	if err != nil || !cfg.WhatsApp.Enabled() || cfg.WhatsApp.Template != "ztix_eticket" || cfg.WhatsApp.Language != "id" ||
		cfg.WhatsApp.APIBase != "https://graph.facebook.com/v22.0" {
		t.Fatalf("konfigurasi lengkap harus diterima dengan nilai bawaan: %+v %v", cfg.WhatsApp, err)
	}

	for k, v := range map[string]string{
		"WHATSAPP_TEMPLATE":      "Tiket ZTix",
		"WHATSAPP_TEMPLATE_LANG": "indonesia",
		"WHATSAPP_API_BASE":      "http://graph.facebook.com/v22.0",
	} {
		t.Setenv(k, v)
		if _, err := Load(); err == nil {
			t.Fatalf("%s=%q harus ditolak", k, v)
		}
		t.Setenv(k, "")
	}
	t.Setenv("WHATSAPP_API_BASE", "http://localhost:9999")
	if _, err := Load(); err != nil {
		t.Fatalf("server tiruan di localhost boleh HTTP saat development: %v", err)
	}
	setProduction(t)
	if _, err := Load(); err == nil {
		t.Fatal("production wajib HTTPS untuk WHATSAPP_API_BASE")
	}
}

func TestEventFinishAfter(t *testing.T) {
	setConfigEnv(t)
	cfg, err := Load()
	if err != nil || cfg.EventFinishAfter != 24*time.Hour {
		t.Fatalf("bawaan EVENT_FINISH_AFTER 24h, dapat %v %v", cfg.EventFinishAfter, err)
	}
	for _, v := range []string{"30m", "721h", "satu hari"} {
		t.Setenv("EVENT_FINISH_AFTER", v)
		if _, err := Load(); err == nil {
			t.Fatalf("EVENT_FINISH_AFTER=%s harus ditolak", v)
		}
	}
	t.Setenv("EVENT_FINISH_AFTER", "6h")
	if cfg, err := Load(); err != nil || cfg.EventFinishAfter != 6*time.Hour {
		t.Fatalf("6h harus diterima: %v %v", cfg.EventFinishAfter, err)
	}
}

func setProduction(t *testing.T) {
	t.Helper()
	t.Setenv("APP_ENV", "production")
	t.Setenv("COOKIE_SECURE", "true")
	t.Setenv("PUBLIC_BASE_URL", "https://ztix.example")
	t.Setenv("GOOGLE_OAUTH_REDIRECT_URL", "https://ztix.example/api/auth/google/callback")
	t.Setenv("XENDIT_SECRET_KEY", "xnd_production_dummy")
}

func TestGoogleOAuthConfigRequiresClientCredentialsTogether(t *testing.T) {
	setConfigEnv(t)
	t.Setenv("GOOGLE_OAUTH_CLIENT_SECRET", "")
	if _, err := Load(); err == nil || !strings.Contains(err.Error(), "harus diisi bersama") {
		t.Fatalf("Load() error = %v, want paired OAuth credential error", err)
	}
}

func TestGoogleOAuthConfigDefaultsLocalCallback(t *testing.T) {
	setConfigEnv(t)
	cfg, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if want := "http://localhost:8080/api/auth/google/callback"; cfg.GoogleOAuthRedirectURL != want {
		t.Fatalf("GoogleOAuthRedirectURL = %q, want %q", cfg.GoogleOAuthRedirectURL, want)
	}
}

func TestGoogleOAuthConfigRequiresHTTPSOutsideLocalDevelopment(t *testing.T) {
	setConfigEnv(t)
	setProduction(t)
	t.Setenv("GOOGLE_OAUTH_REDIRECT_URL", "http://ztix.example/callback")
	if _, err := Load(); err == nil || !strings.Contains(err.Error(), "harus berupa URL HTTPS") {
		t.Fatalf("Load() error = %v, want HTTPS callback error", err)
	}
}

func TestXenditKeyMustMatchEnvironment(t *testing.T) {
	cases := []struct {
		name, env, key, wantErr string
	}{
		{"dev test key", "development", "xnd_development_x", ""},
		{"dev live key", "development", "xnd_production_x", "mode test"},
		{"prod live key", "production", "xnd_production_x", ""},
		{"prod test key", "production", "xnd_development_x", "live"},
		{"empty key", "development", "", "XENDIT_SECRET_KEY wajib"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			setConfigEnv(t)
			if c.env == "production" {
				setProduction(t)
			}
			t.Setenv("XENDIT_SECRET_KEY", c.key)
			_, err := Load()
			if c.wantErr == "" {
				if err != nil {
					t.Fatal(err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), c.wantErr) {
				t.Fatalf("err = %v, ingin mengandung %q", err, c.wantErr)
			}
		})
	}
}

func TestLegacyServerKeyStillRead(t *testing.T) {
	setConfigEnv(t)
	t.Setenv("XENDIT_SECRET_KEY", "")
	t.Setenv("XENDIT_SERVER_KEY", "xnd_development_legacy")
	cfg, err := Load()
	if err != nil || cfg.XenditSecretKey != "xnd_development_legacy" {
		t.Fatalf("XENDIT_SERVER_KEY lama harus tetap terbaca, err=%v", err)
	}
}

func TestWebhookTokenRequired(t *testing.T) {
	setConfigEnv(t)
	t.Setenv("XENDIT_WEBHOOK_TOKEN", "")
	if _, err := Load(); err == nil || !strings.Contains(err.Error(), "XENDIT_WEBHOOK_TOKEN") {
		t.Fatalf("token webhook kosong harus ditolak, err=%v", err)
	}
}

func TestProductionRequiresHTTPSBaseURL(t *testing.T) {
	setConfigEnv(t)
	setProduction(t)
	t.Setenv("PUBLIC_BASE_URL", "http://ztix.example")
	if _, err := Load(); err == nil || !strings.Contains(err.Error(), "PUBLIC_BASE_URL") {
		t.Fatalf("PUBLIC_BASE_URL http harus ditolak di production, err=%v", err)
	}
}

// Variabel yang sudah diset di terminal menang atas backend/.env. Namanya
// dilaporkan (tanpa nilai) agar mudah tahu kenapa isi .env tidak terbaca.
func TestLoadDotEnvReportsProcessOverrides(t *testing.T) {
	path := filepath.Join(t.TempDir(), ".env")
	body := "ZTIX_T_SAME=a\nZTIX_T_DIFF=from-file\nZTIX_T_NEW=new\nZTIX_T_DUP=first\nZTIX_T_DUP=second\n"
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("ZTIX_T_SAME", "a")
	t.Setenv("ZTIX_T_DIFF", "from-terminal")
	t.Setenv("ZTIX_T_NEW", "")
	t.Setenv("ZTIX_T_DUP", "")

	got := loadDotEnv(path)

	if len(got) != 1 || got[0] != "ZTIX_T_DIFF" {
		t.Fatalf("overridden = %v, want [ZTIX_T_DIFF]", got)
	}
	if v := os.Getenv("ZTIX_T_DIFF"); v != "from-terminal" {
		t.Fatalf("nilai terminal harus menang, dapat %q", v)
	}
	if v := os.Getenv("ZTIX_T_NEW"); v != "new" {
		t.Fatalf("variabel kosong harus diisi dari file, dapat %q", v)
	}
	if v := os.Getenv("ZTIX_T_DUP"); v != "first" {
		t.Fatalf("baris pertama harus menang untuk kunci ganda, dapat %q", v)
	}
}
