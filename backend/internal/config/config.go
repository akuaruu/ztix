package config

import (
	"errors"
	"fmt"
	"net/mail"
	"net/url"
	"os"
	"regexp"
	"strconv"
	"strings"
	"time"
)

type Config struct {
	Env                     string // development | production
	HTTPAddr                string
	DatabaseURL             string
	PublicBaseURL           string
	GoogleOAuthClientID     string
	GoogleOAuthClientSecret string
	GoogleOAuthRedirectURL  string
	CookieSecure            bool
	SessionTTL              time.Duration
	ServiceFeeFlat          int64  // biaya layanan per tiket (rupiah)
	XenditSecretKey         string // xnd_development_* (development) atau xnd_production_* (production)
	XenditWebhookToken      string
	HoldSweepInterval       time.Duration
	TrustedProxyHeader      string
	// Bucket Supabase Storage untuk banner dan denah, diakses lewat protokol S3.
	// Kosong berarti unggah gambar dimatikan (dijawab 503).
	Storage StorageConfig
	// Server SMTP untuk mengirim e-ticket (FR-13). Kosong berarti email hanya
	// dicatat ke log.
	Mail MailConfig
	// Redis untuk cache baca dan rate limiter bersama. Kosong berarti tanpa
	// cache: semua baca langsung ke database, rate limit per instance.
	Redis RedisConfig
	// WhatsApp Cloud API untuk mengirim e-ticket (FR-13). Kosong berarti pesan
	// WhatsApp hanya dicatat ke log.
	WhatsApp WhatsAppConfig
	// EventFinishAfter: event tayang berubah menjadi Selesai setelah start_at
	// ditambah durasi ini. Setelah Selesai, event hilang dari katalog dan
	// daftar event petugas, sehingga durasi ini harus menutupi lama acara.
	EventFinishAfter time.Duration
	// Nama variabel di backend/.env yang diabaikan karena environment proses
	// (terminal, docker, platform deploy) sudah mengisinya dengan nilai lain.
	EnvOverrides []string
}

const (
	xenditTestKeyPrefix = "xnd_development_"
	xenditLiveKeyPrefix = "xnd_production_"
)

// StorageConfig diambil dari Dashboard Supabase > Storage > S3 Connection.
// Access key S3 hanya boleh ada di backend/.env, tidak pernah di variabel VITE_.
type StorageConfig struct {
	Endpoint        string // https://<ref>.storage.supabase.co/storage/v1/s3
	Region          string // region proyek Supabase, misalnya ap-northeast-1
	AccessKeyID     string
	SecretAccessKey string
	BannerBucket    string
	VenueMapBucket  string
}

func (s StorageConfig) Enabled() bool { return s.Endpoint != "" }

// MailConfig untuk SMTP. Port 465 memakai TLS sejak awal, port lain wajib
// STARTTLS. AllowPlain hanya true untuk server di localhost di luar production,
// misalnya Mailpit saat development.
type MailConfig struct {
	Host       string
	Port       int
	Username   string
	Password   string
	From       string
	AllowPlain bool
}

func (m MailConfig) Enabled() bool { return m.Host != "" }

// RedisConfig dari REDIS_URL dan REDIS_KEY_PREFIX. URL memuat password, jadi
// jangan pernah dicatat ke log.
type RedisConfig struct {
	URL        string
	KeyPrefix  string
	RequireTLS bool // true di production kecuali Redis di localhost
}

func (r RedisConfig) Enabled() bool { return r.URL != "" }

// WhatsAppConfig untuk WhatsApp Cloud API (Meta). Pesan e-ticket dikirim
// sebagai template karena pembeli belum pernah mengirim pesan ke nomor bisnis.
// AccessToken adalah secret dan tidak pernah dicatat ke log.
type WhatsAppConfig struct {
	APIBase       string // https://graph.facebook.com/v22.0
	PhoneNumberID string
	AccessToken   string
	Template      string
	Language      string
}

func (w WhatsAppConfig) Enabled() bool { return w.AccessToken != "" }

func (c Config) IsProduction() bool { return c.Env == "production" }

// XenditMode untuk log saat start. Tidak pernah mengembalikan isi key.
func (c Config) XenditMode() string {
	if strings.HasPrefix(c.XenditSecretKey, xenditLiveKeyPrefix) {
		return "live"
	}
	return "test"
}

func Load() (Config, error) {
	// Backend hanya membaca backend/.env (dijalankan dari folder backend).
	// .env di root repo khusus frontend, karena keduanya di-deploy terpisah.
	overridden := loadDotEnv(".env")

	c := Config{
		EnvOverrides:            overridden,
		Env:                     get("APP_ENV", "development"),
		HTTPAddr:                get("HTTP_ADDR", ":8080"),
		DatabaseURL:             os.Getenv("DATABASE_URL"),
		PublicBaseURL:           get("PUBLIC_BASE_URL", "http://localhost:8080"),
		GoogleOAuthClientID:     os.Getenv("GOOGLE_OAUTH_CLIENT_ID"),
		GoogleOAuthClientSecret: os.Getenv("GOOGLE_OAUTH_CLIENT_SECRET"),
		GoogleOAuthRedirectURL:  os.Getenv("GOOGLE_OAUTH_REDIRECT_URL"),
		// XENDIT_SERVER_KEY tetap dibaca agar .env lama tidak rusak.
		XenditSecretKey:    get("XENDIT_SECRET_KEY", os.Getenv("XENDIT_SERVER_KEY")),
		XenditWebhookToken: os.Getenv("XENDIT_WEBHOOK_TOKEN"),
		TrustedProxyHeader: os.Getenv("TRUSTED_PROXY_HEADER"),
	}
	var err error
	if c.CookieSecure, err = getBool("COOKIE_SECURE", c.Env == "production"); err != nil {
		return c, err
	}
	if c.SessionTTL, err = getDuration("SESSION_TTL", 12*time.Hour); err != nil {
		return c, err
	}
	if c.HoldSweepInterval, err = getDuration("HOLD_SWEEP_INTERVAL", 30*time.Second); err != nil {
		return c, err
	}
	fee, err := strconv.ParseInt(get("SERVICE_FEE_FLAT", "5000"), 10, 64)
	if err != nil {
		return c, fmt.Errorf("SERVICE_FEE_FLAT: %w", err)
	}
	c.ServiceFeeFlat = fee

	if c.DatabaseURL == "" {
		return c, errors.New("DATABASE_URL wajib diisi")
	}
	if (c.GoogleOAuthClientID == "") != (c.GoogleOAuthClientSecret == "") {
		return c, errors.New("GOOGLE_OAUTH_CLIENT_ID dan GOOGLE_OAUTH_CLIENT_SECRET harus diisi bersama")
	}
	if c.GoogleOAuthClientID != "" {
		if c.GoogleOAuthRedirectURL == "" {
			c.GoogleOAuthRedirectURL = strings.TrimRight(c.PublicBaseURL, "/") + "/api/auth/google/callback"
		}
		callback, err := url.Parse(c.GoogleOAuthRedirectURL)
		if err != nil || callback.Host == "" || (callback.Scheme != "https" && !(c.Env != "production" && callback.Scheme == "http" && (callback.Hostname() == "localhost" || callback.Hostname() == "127.0.0.1"))) {
			return c, errors.New("GOOGLE_OAUTH_REDIRECT_URL harus berupa URL HTTPS (HTTP hanya untuk localhost development)")
		}
	}
	if err := c.validateXendit(); err != nil {
		return c, err
	}
	if c.Storage, err = loadStorage(c.Env); err != nil {
		return c, err
	}
	if c.Mail, err = loadMail(c.Env); err != nil {
		return c, err
	}
	if c.Redis, err = loadRedis(c.Env); err != nil {
		return c, err
	}
	if c.WhatsApp, err = loadWhatsApp(c.Env); err != nil {
		return c, err
	}
	if c.EventFinishAfter, err = getDuration("EVENT_FINISH_AFTER", 24*time.Hour); err != nil {
		return c, err
	}
	if c.EventFinishAfter < time.Hour || c.EventFinishAfter > 30*24*time.Hour {
		return c, errors.New("EVENT_FINISH_AFTER harus antara 1h dan 720h, misalnya 24h")
	}
	if c.IsProduction() {
		if !c.CookieSecure {
			return c, errors.New("COOKIE_SECURE harus true di production")
		}
		if u, err := url.Parse(c.PublicBaseURL); err != nil || u.Scheme != "https" || u.Host == "" {
			return c, errors.New("PUBLIC_BASE_URL harus HTTPS di production")
		}
	}
	if c.HoldSweepInterval > 60*time.Second {
		return c, errors.New("HOLD_SWEEP_INTERVAL tidak boleh lebih dari 60s (NFR-03)")
	}
	return c, nil
}

// validateXendit memastikan key cocok dengan lingkungan: development hanya boleh
// memakai key mode test agar tidak ada uang sungguhan yang bergerak, sedangkan
// production wajib memakai key live.
func (c Config) validateXendit() error {
	if c.XenditSecretKey == "" {
		return errors.New("XENDIT_SECRET_KEY wajib diisi (ambil dari Dashboard Xendit > Settings > API Keys)")
	}
	if c.XenditWebhookToken == "" {
		return errors.New("XENDIT_WEBHOOK_TOKEN wajib diisi (Dashboard Xendit > Settings > Webhooks)")
	}
	if len(c.XenditWebhookToken) < 32 {
		return errors.New("XENDIT_WEBHOOK_TOKEN terlalu pendek, salin token verifikasi dari Dashboard Xendit")
	}
	if c.IsProduction() {
		if !strings.HasPrefix(c.XenditSecretKey, xenditLiveKeyPrefix) {
			return errors.New("production wajib memakai XENDIT_SECRET_KEY live (xnd_production_...)")
		}
		return nil
	}
	if !strings.HasPrefix(c.XenditSecretKey, xenditTestKeyPrefix) {
		return errors.New("development hanya boleh memakai XENDIT_SECRET_KEY mode test (xnd_development_...)")
	}
	return nil
}

// loadStorage membaca konfigurasi bucket. Semua variabel boleh kosong (fitur
// gambar mati), tetapi bila salah satu diisi, sisanya wajib lengkap agar salah
// ketik tidak baru ketahuan saat penyelenggara mengunggah.
func loadStorage(env string) (StorageConfig, error) {
	s := StorageConfig{
		Endpoint:        os.Getenv("SUPABASE_S3_ENDPOINT"),
		Region:          os.Getenv("SUPABASE_S3_REGION"),
		AccessKeyID:     os.Getenv("SUPABASE_ACCESS_KEY_ID"),
		SecretAccessKey: os.Getenv("SUPABASE_SECRET_ACCESS_KEY"),
		BannerBucket:    get("SUPABASE_BANNER_BUCKET", "event-banner"),
		VenueMapBucket:  get("SUPABASE_VENUE_MAP_BUCKET", "event-denah"),
	}
	if s.Endpoint == "" && s.AccessKeyID == "" && s.SecretAccessKey == "" {
		return StorageConfig{}, nil
	}
	if s.Endpoint == "" || s.AccessKeyID == "" || s.SecretAccessKey == "" || s.Region == "" {
		return s, errors.New("SUPABASE_S3_ENDPOINT, SUPABASE_S3_REGION, SUPABASE_ACCESS_KEY_ID, dan SUPABASE_SECRET_ACCESS_KEY harus diisi bersama")
	}
	u, err := url.Parse(s.Endpoint)
	local := u != nil && (u.Hostname() == "localhost" || u.Hostname() == "127.0.0.1")
	if err != nil || u.Host == "" || !(u.Scheme == "https" || (env != "production" && u.Scheme == "http" && local)) {
		return s, errors.New("SUPABASE_S3_ENDPOINT harus URL HTTPS, misalnya https://<ref>.storage.supabase.co/storage/v1/s3")
	}
	if s.BannerBucket == "" || s.VenueMapBucket == "" {
		return s, errors.New("nama bucket banner dan denah tidak boleh kosong")
	}
	return s, nil
}

// loadMail membaca SMTP_*. Semua kosong berarti email dimatikan; bila host
// diisi, alamat pengirim wajib ada agar salah isi ketahuan saat start.
func loadMail(env string) (MailConfig, error) {
	m := MailConfig{
		Host:     strings.TrimSpace(os.Getenv("SMTP_HOST")),
		Username: os.Getenv("SMTP_USERNAME"),
		Password: os.Getenv("SMTP_PASSWORD"),
		From:     strings.TrimSpace(os.Getenv("SMTP_FROM")),
	}
	if m.Host == "" {
		if m.From != "" || m.Username != "" || m.Password != "" {
			return m, errors.New("SMTP_HOST wajib diisi bila SMTP_FROM, SMTP_USERNAME, atau SMTP_PASSWORD diisi")
		}
		return MailConfig{}, nil
	}
	port, err := strconv.Atoi(get("SMTP_PORT", "587"))
	if err != nil || port < 1 || port > 65535 {
		return m, errors.New("SMTP_PORT harus angka 1-65535, biasanya 587 (STARTTLS) atau 465 (TLS)")
	}
	m.Port = port
	if addr, err := mail.ParseAddress(m.From); err != nil || addr.Address == "" {
		return m, errors.New(`SMTP_FROM wajib berupa alamat email, misalnya "ZTix <tiket@domainmu.id>"`)
	}
	if (m.Username == "") != (m.Password == "") {
		return m, errors.New("SMTP_USERNAME dan SMTP_PASSWORD harus diisi bersama")
	}
	m.AllowPlain = env != "production" && (m.Host == "localhost" || m.Host == "127.0.0.1")
	return m, nil
}

// loadRedis membaca REDIS_URL. Production wajib rediss:// (TLS) kecuali Redis
// berada di mesin yang sama. Pesan galat tidak pernah memuat URL karena URL
// berisi password.
func loadRedis(env string) (RedisConfig, error) {
	r := RedisConfig{
		URL:       strings.TrimSpace(os.Getenv("REDIS_URL")),
		KeyPrefix: get("REDIS_KEY_PREFIX", "ztix:"),
	}
	if r.URL == "" {
		return RedisConfig{}, nil
	}
	u, err := url.Parse(r.URL)
	if err != nil || u.Hostname() == "" || (u.Scheme != "redis" && u.Scheme != "rediss") {
		return RedisConfig{}, errors.New("REDIS_URL harus berformat redis://host:port/db atau rediss://host:port/db")
	}
	local := u.Hostname() == "localhost" || u.Hostname() == "127.0.0.1"
	r.RequireTLS = env == "production" && !local
	if r.RequireTLS && u.Scheme != "rediss" {
		return RedisConfig{}, errors.New("REDIS_URL wajib rediss:// (TLS) di production bila Redis tidak berada di localhost")
	}
	if strings.ContainsAny(r.KeyPrefix, " \t\r\n") || len(r.KeyPrefix) > 32 {
		return RedisConfig{}, errors.New("REDIS_KEY_PREFIX maksimal 32 karakter tanpa spasi, misalnya ztix:")
	}
	return r, nil
}

var (
	waPhoneIDRe  = regexp.MustCompile(`^[0-9]{5,30}$`)
	waTemplateRe = regexp.MustCompile(`^[a-z0-9_]{1,512}$`)
	waLangRe     = regexp.MustCompile(`^[a-z]{2,3}(_[A-Z]{2})?$`)
)

// loadWhatsApp membaca WHATSAPP_*. Token dan Phone Number ID diisi bersama.
// Pesan galat tidak pernah memuat token.
func loadWhatsApp(env string) (WhatsAppConfig, error) {
	w := WhatsAppConfig{
		APIBase:       strings.TrimRight(get("WHATSAPP_API_BASE", "https://graph.facebook.com/v22.0"), "/"),
		PhoneNumberID: strings.TrimSpace(os.Getenv("WHATSAPP_PHONE_NUMBER_ID")),
		AccessToken:   strings.TrimSpace(os.Getenv("WHATSAPP_ACCESS_TOKEN")),
		Template:      get("WHATSAPP_TEMPLATE", "ztix_eticket"),
		Language:      get("WHATSAPP_TEMPLATE_LANG", "id"),
	}
	if w.AccessToken == "" && w.PhoneNumberID == "" {
		return WhatsAppConfig{}, nil
	}
	if w.AccessToken == "" || w.PhoneNumberID == "" {
		return WhatsAppConfig{}, errors.New("WHATSAPP_ACCESS_TOKEN dan WHATSAPP_PHONE_NUMBER_ID harus diisi bersama")
	}
	if !waPhoneIDRe.MatchString(w.PhoneNumberID) {
		return WhatsAppConfig{}, errors.New("WHATSAPP_PHONE_NUMBER_ID berupa angka dari Meta App > WhatsApp > API Setup, bukan nomor telepon")
	}
	if strings.ContainsAny(w.AccessToken, " \t\r\n") {
		return WhatsAppConfig{}, errors.New("WHATSAPP_ACCESS_TOKEN tidak boleh berisi spasi")
	}
	if !waTemplateRe.MatchString(w.Template) {
		return WhatsAppConfig{}, errors.New("WHATSAPP_TEMPLATE hanya huruf kecil, angka, dan garis bawah, misalnya ztix_eticket")
	}
	if !waLangRe.MatchString(w.Language) {
		return WhatsAppConfig{}, errors.New("WHATSAPP_TEMPLATE_LANG berupa kode bahasa template, misalnya id atau en_US")
	}
	u, err := url.Parse(w.APIBase)
	local := u != nil && (u.Hostname() == "localhost" || u.Hostname() == "127.0.0.1")
	if err != nil || u.Host == "" || !(u.Scheme == "https" || (env != "production" && u.Scheme == "http" && local)) {
		return WhatsAppConfig{}, errors.New("WHATSAPP_API_BASE harus URL HTTPS, misalnya https://graph.facebook.com/v22.0")
	}
	return w, nil
}

// loadDotEnv mengisi variabel yang belum ada di environment proses. Variabel
// yang sudah diset di terminal tetap menang, dan namanya dikembalikan bila
// nilainya berbeda dengan file, agar penyebab "kok tidak terbaca" mudah dilacak.
// Hanya nama yang dikembalikan, tidak pernah nilainya.
func loadDotEnv(paths ...string) (overridden []string) {
	seen := map[string]bool{}
	for _, path := range paths {
		b, err := os.ReadFile(path)
		if err != nil {
			continue
		}
		for _, line := range strings.Split(string(b), "\n") {
			line = strings.TrimSpace(line)
			if line == "" || strings.HasPrefix(line, "#") {
				continue
			}
			k, v, ok := strings.Cut(line, "=")
			if !ok {
				continue
			}
			k = strings.TrimSpace(k)
			v = strings.Trim(strings.TrimSpace(v), `"'`)
			if k == "" || seen[k] {
				continue // baris pertama yang menang bila kunci ditulis dua kali
			}
			seen[k] = true
			if cur := os.Getenv(k); cur == "" {
				_ = os.Setenv(k, v)
			} else if cur != v {
				overridden = append(overridden, k)
			}
		}
	}
	return overridden
}

func get(k, def string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return def
}

func getBool(k string, def bool) (bool, error) {
	v := os.Getenv(k)
	if v == "" {
		return def, nil
	}
	b, err := strconv.ParseBool(v)
	if err != nil {
		return false, fmt.Errorf("%s: %w", k, err)
	}
	return b, nil
}

func getDuration(k string, def time.Duration) (time.Duration, error) {
	v := os.Getenv(k)
	if v == "" {
		return def, nil
	}
	d, err := time.ParseDuration(v)
	if err != nil {
		return 0, fmt.Errorf("%s: %w", k, err)
	}
	return d, nil
}
