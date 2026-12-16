package storage

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"ztix/internal/domain"
)

// fakeS3 meniru endpoint S3 Supabase secukupnya: path-style
// /storage/v1/s3/<bucket>/<key>, dan memeriksa header tanda tangan.
type fakeS3 struct {
	mu   sync.Mutex
	objs map[string][]byte
	ct   map[string]string
	t    *testing.T
}

func (f *fakeS3) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	auth := r.Header.Get("Authorization")
	if !strings.HasPrefix(auth, "AWS4-HMAC-SHA256 Credential=AKID/20261214/ap-northeast-1/s3/aws4_request, SignedHeaders=") ||
		!strings.Contains(auth, "host;") || !strings.Contains(auth, "x-amz-content-sha256;x-amz-date") {
		f.t.Errorf("header Authorization tidak sesuai SigV4: %q", auth)
	}
	if strings.Contains(auth, "rahasia") {
		f.t.Error("secret key tidak boleh terkirim")
	}
	body, _ := io.ReadAll(r.Body)
	sum := sha256.Sum256(body)
	if r.Header.Get("x-amz-content-sha256") != hex.EncodeToString(sum[:]) {
		f.t.Errorf("x-amz-content-sha256 tidak cocok dengan body")
	}
	if r.Header.Get("x-amz-date") != "20261214T080000Z" {
		f.t.Errorf("x-amz-date salah: %q", r.Header.Get("x-amz-date"))
	}
	key := strings.TrimPrefix(r.URL.Path, "/storage/v1/s3/")
	switch r.Method {
	case http.MethodPut:
		f.objs[key] = body
		f.ct[key] = r.Header.Get("Content-Type")
	case http.MethodGet:
		d, ok := f.objs[key]
		if !ok {
			w.WriteHeader(http.StatusNotFound)
			_, _ = io.WriteString(w, `<Error><Code>NoSuchKey</Code></Error>`)
			return
		}
		w.Header().Set("Content-Type", f.ct[key])
		_, _ = w.Write(d)
	case http.MethodDelete:
		delete(f.objs, key)
		w.WriteHeader(http.StatusNoContent)
	case http.MethodHead:
		if key != "event-banner" {
			w.WriteHeader(http.StatusNotFound)
		}
	}
}

func newTestS3(t *testing.T) (*S3, *fakeS3) {
	t.Helper()
	f := &fakeS3{objs: map[string][]byte{}, ct: map[string]string{}, t: t}
	srv := httptest.NewServer(f)
	t.Cleanup(srv.Close)
	s, err := NewS3(S3Config{Endpoint: srv.URL + "/storage/v1/s3/", Region: "ap-northeast-1",
		AccessKeyID: "AKID", SecretAccessKey: "rahasia", Bucket: "event-banner"})
	if err != nil {
		t.Fatal(err)
	}
	s.now = func() time.Time { return time.Date(2026, 12, 14, 15, 0, 0, 0, time.FixedZone("WIB", 7*3600)) }
	return s, f
}

func TestS3PutGetDelete(t *testing.T) {
	s, f := newTestS3(t)
	ctx := t.Context()
	key := "events/2b1f0000-0000-4000-8000-000000000001/a1.png"

	if err := s.Ping(ctx); err != nil {
		t.Fatalf("bucket yang ada harus lolos ping: %v", err)
	}
	if err := s.Put(ctx, key, "image/png", []byte("\x89PNGisi")); err != nil {
		t.Fatal(err)
	}
	if _, ok := f.objs["event-banner/"+key]; !ok {
		t.Fatalf("objek harus tersimpan di path-style bucket/key, isi: %v", f.objs)
	}
	data, ct, err := s.Get(ctx, key)
	if err != nil || string(data) != "\x89PNGisi" || ct != "image/png" {
		t.Fatalf("Get: %q %q %v", data, ct, err)
	}
	if err := s.Delete(ctx, key); err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.Get(ctx, key); !errors.Is(err, ErrNotFound) || !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("objek terhapus harus ErrNotFound (juga domain.ErrNotFound), dapat %v", err)
	}
	// Menghapus objek yang sudah tidak ada tetap berhasil.
	if err := s.Delete(ctx, key); err != nil {
		t.Fatalf("hapus ulang harus berhasil: %v", err)
	}

	other, _ := NewS3(S3Config{Endpoint: s.base.String(), Region: "ap-northeast-1", AccessKeyID: "AKID",
		SecretAccessKey: "rahasia", Bucket: "tidak-ada"})
	other.now = s.now
	if err := other.Ping(ctx); err == nil {
		t.Fatal("bucket yang tidak ada harus gagal ping")
	}
}

func TestS3SigningKeyMatchesAWSVector(t *testing.T) {
	// Vektor dari dokumentasi AWS "Examples of how to derive a signing key
	// for Signature Version 4" (layanan iam). Memastikan rantai HMAC benar.
	k := hmacSHA256([]byte("AWS4wJalrXUtnFEMI/K7MDENG+bPxRfiCYEXAMPLEKEY"), "20120215")
	k = hmacSHA256(k, "us-east-1")
	k = hmacSHA256(k, "iam")
	k = hmacSHA256(k, "aws4_request")
	if got := hex.EncodeToString(k); got != "f4780e2d9f65fa895f9c67b32ce1baf0b0d8a43505a000a1a9e090d414db404d" {
		t.Fatalf("signing key salah: %s", got)
	}
}

func TestNewS3RejectsIncompleteConfig(t *testing.T) {
	for _, c := range []S3Config{
		{Endpoint: "bukan url", Region: "r", AccessKeyID: "a", SecretAccessKey: "s", Bucket: "b"},
		{Endpoint: "https://x.supabase.co/storage/v1/s3", AccessKeyID: "a", SecretAccessKey: "s", Bucket: "b"},
		{Endpoint: "https://x.supabase.co/storage/v1/s3", Region: "r", SecretAccessKey: "s", Bucket: "b"},
	} {
		if _, err := NewS3(c); err == nil {
			t.Errorf("konfigurasi tidak lengkap harus ditolak: %+v", c)
		}
	}
	if got := uriEncode("a b/ç", true); got != "a%20b/%C3%A7" {
		t.Fatalf("uriEncode salah: %q", got)
	}
}
