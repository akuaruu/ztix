// Package storage menyimpan berkas gambar event (banner dan denah) di bucket
// Supabase Storage lewat protokol S3. Bucket bersifat privat: browser tidak
// pernah mengakses Supabase langsung, karena gambar selalu disajikan ulang oleh
// backend dari origin ZTix sendiri. Dengan begitu CSP img-src 'self' tidak perlu
// dilonggarkan dan event draft tetap tidak bisa dilihat orang lain.
//
// Penandatanganan request memakai AWS Signature Version 4 yang ditulis dengan
// pustaka standar, sehingga tidak ada dependency baru.
package storage

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"time"

	"ztix/internal/domain"
)

// ErrNotFound dikembalikan bila objek tidak ada di bucket. Membungkus
// domain.ErrNotFound agar pemanggil cukup memeriksa error domain.
var ErrNotFound = fmt.Errorf("%w: objek tidak ada di bucket", domain.ErrNotFound)

// MaxObjectBytes membatasi ukuran objek yang dibaca balik, sebagai pengaman bila
// bucket berisi berkas yang tidak diunggah lewat ZTix.
const MaxObjectBytes = 8 << 20

// S3Config berisi alamat endpoint S3 Supabase, misalnya
// https://<ref>.storage.supabase.co/storage/v1/s3, beserta access key S3 dari
// Dashboard Supabase > Storage > S3 Connection.
type S3Config struct {
	Endpoint        string
	Region          string
	AccessKeyID     string
	SecretAccessKey string
	Bucket          string
}

type S3 struct {
	base   *url.URL
	cfg    S3Config
	client *http.Client
	now    func() time.Time
}

func NewS3(cfg S3Config) (*S3, error) {
	u, err := url.Parse(strings.TrimRight(cfg.Endpoint, "/"))
	if err != nil || u.Host == "" || (u.Scheme != "https" && u.Scheme != "http") {
		return nil, errors.New("endpoint S3 tidak sah")
	}
	if cfg.Region == "" || cfg.AccessKeyID == "" || cfg.SecretAccessKey == "" || cfg.Bucket == "" {
		return nil, errors.New("region, access key, secret, dan bucket S3 wajib diisi")
	}
	return &S3{base: u, cfg: cfg, client: &http.Client{Timeout: 20 * time.Second}, now: time.Now}, nil
}

func (s *S3) Bucket() string { return s.cfg.Bucket }

// Put mengunggah objek. Kunci objek dibuat oleh ZTix sendiri (UUID), bukan
// dari nama berkas pengguna.
func (s *S3) Put(ctx context.Context, key, contentType string, data []byte) error {
	resp, err := s.do(ctx, http.MethodPut, s.objectPath(key), data, map[string]string{"Content-Type": contentType})
	if err != nil {
		return err
	}
	defer drain(resp)
	if resp.StatusCode/100 != 2 {
		return s3Error("unggah", resp)
	}
	return nil
}

// Get membaca isi objek beserta Content-Type yang tersimpan.
func (s *S3) Get(ctx context.Context, key string) ([]byte, string, error) {
	resp, err := s.do(ctx, http.MethodGet, s.objectPath(key), nil, nil)
	if err != nil {
		return nil, "", err
	}
	defer drain(resp)
	if resp.StatusCode == http.StatusNotFound {
		return nil, "", ErrNotFound
	}
	if resp.StatusCode/100 != 2 {
		return nil, "", s3Error("unduh", resp)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, MaxObjectBytes+1))
	if err != nil {
		return nil, "", fmt.Errorf("storage: baca objek: %w", err)
	}
	if len(data) > MaxObjectBytes {
		return nil, "", errors.New("storage: objek melebihi batas ukuran")
	}
	return data, resp.Header.Get("Content-Type"), nil
}

// Delete menghapus objek. Objek yang sudah tidak ada dianggap berhasil.
func (s *S3) Delete(ctx context.Context, key string) error {
	resp, err := s.do(ctx, http.MethodDelete, s.objectPath(key), nil, nil)
	if err != nil {
		return err
	}
	defer drain(resp)
	if resp.StatusCode/100 != 2 && resp.StatusCode != http.StatusNotFound {
		return s3Error("hapus", resp)
	}
	return nil
}

// Ping memeriksa bahwa bucket ada dan kredensial diterima (HeadBucket).
func (s *S3) Ping(ctx context.Context) error {
	resp, err := s.do(ctx, http.MethodHead, s.base.Path+"/"+uriEncode(s.cfg.Bucket, false), nil, nil)
	if err != nil {
		return err
	}
	defer drain(resp)
	if resp.StatusCode/100 != 2 {
		return fmt.Errorf("storage: bucket %q tidak bisa diakses (HTTP %d)", s.cfg.Bucket, resp.StatusCode)
	}
	return nil
}

func (s *S3) objectPath(key string) string {
	return s.base.Path + "/" + uriEncode(s.cfg.Bucket, false) + "/" + uriEncode(strings.TrimLeft(key, "/"), true)
}

func (s *S3) do(ctx context.Context, method, path string, body []byte, extra map[string]string) (*http.Response, error) {
	u := *s.base
	u.Path, u.RawPath = "", path
	if p, err := url.PathUnescape(path); err == nil {
		u.Path = p
	}
	req, err := http.NewRequestWithContext(ctx, method, u.String(), bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	if body == nil {
		req.Body, req.ContentLength = http.NoBody, 0
	}
	for k, v := range extra {
		req.Header.Set(k, v)
	}
	s.sign(req, path, body)
	resp, err := s.client.Do(req)
	if err != nil {
		// Pesan error http.Client bisa memuat URL; URL tidak berisi rahasia
		// karena autentikasi ada di header.
		return nil, fmt.Errorf("storage: %s gagal: %w", method, err)
	}
	return resp, nil
}

// sign menambahkan header Authorization AWS SigV4 untuk layanan s3.
func (s *S3) sign(req *http.Request, path string, body []byte) {
	now := s.now().UTC()
	amzDate := now.Format("20060102T150405Z")
	day := now.Format("20060102")
	payloadHash := sha256Hex(body)

	req.Header.Set("x-amz-date", amzDate)
	req.Header.Set("x-amz-content-sha256", payloadHash)

	headers := map[string]string{"host": req.URL.Host}
	for k, v := range req.Header {
		lk := strings.ToLower(k)
		if lk == "content-type" || strings.HasPrefix(lk, "x-amz-") {
			headers[lk] = strings.TrimSpace(strings.Join(v, ","))
		}
	}
	names := make([]string, 0, len(headers))
	for k := range headers {
		names = append(names, k)
	}
	sort.Strings(names)
	var canonHeaders strings.Builder
	for _, k := range names {
		canonHeaders.WriteString(k + ":" + headers[k] + "\n")
	}
	signed := strings.Join(names, ";")

	canonical := strings.Join([]string{
		req.Method, path, req.URL.RawQuery, canonHeaders.String(), signed, payloadHash,
	}, "\n")
	scope := day + "/" + s.cfg.Region + "/s3/aws4_request"
	toSign := "AWS4-HMAC-SHA256\n" + amzDate + "\n" + scope + "\n" + sha256Hex([]byte(canonical))

	k := hmacSHA256([]byte("AWS4"+s.cfg.SecretAccessKey), day)
	k = hmacSHA256(k, s.cfg.Region)
	k = hmacSHA256(k, "s3")
	k = hmacSHA256(k, "aws4_request")
	sig := hex.EncodeToString(hmacSHA256(k, toSign))

	req.Header.Set("Authorization", fmt.Sprintf("AWS4-HMAC-SHA256 Credential=%s/%s, SignedHeaders=%s, Signature=%s",
		s.cfg.AccessKeyID, scope, signed, sig))
}

// uriEncode mengikuti aturan SigV4: hanya huruf, angka, '-', '_', '.', '~'
// yang tidak di-encode. Garis miring dipertahankan untuk kunci objek.
func uriEncode(s string, keepSlash bool) string {
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case c >= 'A' && c <= 'Z', c >= 'a' && c <= 'z', c >= '0' && c <= '9', c == '-', c == '_', c == '.', c == '~':
			b.WriteByte(c)
		case c == '/' && keepSlash:
			b.WriteByte(c)
		default:
			fmt.Fprintf(&b, "%%%02X", c)
		}
	}
	return b.String()
}

func sha256Hex(b []byte) string {
	h := sha256.Sum256(b)
	return hex.EncodeToString(h[:])
}

func hmacSHA256(key []byte, msg string) []byte {
	m := hmac.New(sha256.New, key)
	m.Write([]byte(msg))
	return m.Sum(nil)
}

func drain(resp *http.Response) {
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 64<<10))
	resp.Body.Close()
}

// s3Error hanya mengambil kode error S3 (misalnya NoSuchBucket), tidak
// seluruh body, agar log tetap pendek dan tidak memuat data lain.
func s3Error(op string, resp *http.Response) error {
	b, _ := io.ReadAll(io.LimitReader(resp.Body, 4<<10))
	code := between(string(b), "<Code>", "</Code>")
	if code == "" {
		code = between(string(b), `"error":"`, `"`)
	}
	return fmt.Errorf("storage: %s gagal (HTTP %d %s)", op, resp.StatusCode, code)
}

func between(s, a, b string) string {
	i := strings.Index(s, a)
	if i < 0 {
		return ""
	}
	s = s[i+len(a):]
	if j := strings.Index(s, b); j >= 0 && j <= 64 {
		return s[:j]
	}
	return ""
}
