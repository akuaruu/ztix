package event

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"image"
	"image/jpeg"
	"image/png"
	"log/slog"
	"net/http"
	"time"

	"ztix/internal/domain"
	"ztix/internal/idgen"
)

// MediaKind membedakan gambar event yang disimpan di bucket.
type MediaKind string

const (
	MediaBanner   MediaKind = "BANNER"    // sampul kartu dan halaman detail
	MediaVenueMap MediaKind = "VENUE_MAP" // denah venue: panggung, zona, pintu masuk
)

// mediaRule adalah kriteria unggahan per jenis gambar. Nilai yang sama ditulis
// di frontend (BannerUploader dan VenueMapUploader) dan docs/api/openapi.yaml.
type mediaRule struct {
	label     string
	maxBytes  int
	minWidth  int
	minHeight int
	minLong   int // sisi terpanjang minimal
	maxSide   int
	minRatio  float64 // lebar/tinggi, 0 berarti bebas
	maxRatio  float64
}

var mediaRules = map[MediaKind]mediaRule{
	// Banner dipakai kartu 16:10 dan hero lebar, jadi rasio 1,5 sampai 2,2
	// (16:10, 16:9, dan 2:1 masuk). Lebar minimal 1200 agar tetap tajam di hero.
	MediaBanner: {label: "banner", maxBytes: 600 << 10, minWidth: 1200, minHeight: 600, minLong: 1200,
		maxSide: 4000, minRatio: 1.5, maxRatio: 2.2},
	// Denah harus terbaca saat diperbesar di ponsel, jadi sisi terpanjang
	// minimal 1000 px. Rasio bebas karena bentuk venue berbeda-beda.
	MediaVenueMap: {label: "denah", maxBytes: 2 << 20, minWidth: 400, minHeight: 400, minLong: 1000, maxSide: 4000},
}

// MaxMediaBytes adalah batas terbesar di antara semua jenis, dipakai handler
// untuk membatasi ukuran body request (base64 ditambah sedikit JSON).
const MaxMediaBytes = 2 << 20

// Image adalah gambar yang sudah lolos pemeriksaan dan disimpan ulang
// (re-encode) oleh server, sehingga metadata EXIF seperti lokasi GPS dan data
// tersembunyi di luar piksel ikut terbuang.
type Image struct {
	ContentType string
	Data        []byte
	Width       int
	Height      int
	UpdatedAt   time.Time
}

// Media adalah catatan gambar di tabel event_media. Isinya ada di bucket.
type Media struct {
	Kind        MediaKind
	ObjectPath  string
	ContentType string
	Size        int
	Width       int
	Height      int
	UpdatedAt   time.Time
}

// ObjectStore adalah bucket penyimpanan gambar. Implementasinya
// storage.S3 (Supabase Storage), sedangkan test memakai map di memori.
type ObjectStore interface {
	Put(ctx context.Context, key, contentType string, data []byte) error
	Get(ctx context.Context, key string) ([]byte, string, error)
	Delete(ctx context.Context, key string) error
}

// MediaRepository dipisah dari Repository agar fake di test lama tidak perlu
// diubah. CatalogRepository mengimplementasikan keduanya.
type MediaRepository interface {
	// SaveMedia menyimpan atau mengganti catatan gambar dan mengembalikan path
	// objek lama (kosong bila belum ada) agar objeknya bisa dihapus.
	SaveMedia(ctx context.Context, eventID string, m Media) (oldPath string, err error)
	// DeleteMedia menghapus catatan gambar dan mengembalikan path objeknya.
	// ErrNotFound bila tidak ada gambar sama sekali.
	DeleteMedia(ctx context.Context, eventID string, kind MediaKind) (oldPath string, err error)
	GetMedia(ctx context.Context, eventID string, kind MediaKind) (Media, error)
	// GetLegacyBanner membaca banner lama yang masih tersimpan sebagai bytea
	// di tabel event_banners (sebelum migrasi 0006).
	GetLegacyBanner(ctx context.Context, eventID string) (Image, error)
}

// UseMediaStores memasang bucket per jenis gambar. Tanpa bucket, unggah dan
// tampil gambar baru dijawab ErrStorageUnavailable, sedangkan banner lama di
// database tetap bisa ditampilkan.
func (s *Service) UseMediaStores(stores map[MediaKind]ObjectStore, log *slog.Logger) {
	s.stores = stores
	if log != nil {
		s.log = log
	}
}

// ParseImage memeriksa isi gambar, bukan nama file atau Content-Type dari
// klien: jenis dikenali dari byte awal, ukuran piksel dibaca dari header
// sebelum gambar didekode penuh (mencegah decompression bomb), lalu gambar
// disimpan ulang dalam format yang sama.
func ParseImage(kind MediaKind, b64 string) (Image, error) {
	rule, ok := mediaRules[kind]
	if !ok {
		return Image{}, domain.ErrNotFound
	}
	tooBig := fmt.Errorf("%w: ukuran %s maksimal %s", domain.ErrInvalidInput, rule.label, humanBytes(rule.maxBytes))
	if base64.StdEncoding.DecodedLen(len(b64)) > rule.maxBytes+3 {
		return Image{}, tooBig
	}
	data, err := base64.StdEncoding.DecodeString(b64)
	if err != nil || len(data) == 0 {
		return Image{}, fmt.Errorf("%w: data %s bukan base64 yang sah", domain.ErrInvalidInput, rule.label)
	}
	if len(data) > rule.maxBytes {
		return Image{}, tooBig
	}
	ct := http.DetectContentType(data)
	if ct != "image/jpeg" && ct != "image/png" {
		return Image{}, fmt.Errorf("%w: %s harus JPEG atau PNG", domain.ErrInvalidInput, rule.label)
	}
	cfg, format, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil || "image/"+format != ct {
		return Image{}, fmt.Errorf("%w: berkas %s rusak", domain.ErrInvalidInput, rule.label)
	}
	if err := rule.check(cfg.Width, cfg.Height); err != nil {
		return Image{}, err
	}
	img, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return Image{}, fmt.Errorf("%w: berkas %s rusak", domain.ErrInvalidInput, rule.label)
	}
	var out bytes.Buffer
	if ct == "image/png" {
		err = (&png.Encoder{CompressionLevel: png.BestCompression}).Encode(&out, img)
	} else {
		err = jpeg.Encode(&out, img, &jpeg.Options{Quality: 85})
	}
	if err != nil {
		return Image{}, fmt.Errorf("simpan ulang %s: %w", rule.label, err)
	}
	// PNG berisi derau bisa membesar setelah disimpan ulang. Batasi agar
	// bucket dan respons tetap ringan.
	if out.Len() > 2*rule.maxBytes {
		return Image{}, fmt.Errorf("%w: %s terlalu rumit untuk PNG, simpan sebagai JPEG lalu unggah lagi", domain.ErrInvalidInput, rule.label)
	}
	return Image{ContentType: ct, Data: out.Bytes(), Width: cfg.Width, Height: cfg.Height}, nil
}

func (r mediaRule) check(w, h int) error {
	long := max(w, h)
	if w > r.maxSide || h > r.maxSide || w < r.minWidth || h < r.minHeight || long < r.minLong {
		if r.minRatio > 0 {
			return fmt.Errorf("%w: ukuran %s minimal %dx%d dan maksimal %dx%d piksel", domain.ErrInvalidInput,
				r.label, r.minWidth, r.minHeight, r.maxSide, r.maxSide)
		}
		return fmt.Errorf("%w: sisi terpanjang %s %d-%d piksel dan sisi terpendek minimal %d piksel",
			domain.ErrInvalidInput, r.label, r.minLong, r.maxSide, min(r.minWidth, r.minHeight))
	}
	if r.minRatio > 0 {
		ratio := float64(w) / float64(h)
		if ratio < r.minRatio || ratio > r.maxRatio {
			return fmt.Errorf("%w: rasio %s harus antara 3:2 dan 11:5 (misalnya 16:10, 16:9, atau 2:1)", domain.ErrInvalidInput, r.label)
		}
	}
	return nil
}

func humanBytes(n int) string {
	if n >= 1<<20 {
		return fmt.Sprintf("%d MB", n>>20)
	}
	return fmt.Sprintf("%d KB", n>>10)
}

func (s *Service) mediaRepo() (MediaRepository, error) {
	mr, ok := s.repo.(MediaRepository)
	if !ok {
		return nil, errors.New("repository tidak mendukung media")
	}
	return mr, nil
}

func (s *Service) store(kind MediaKind) (ObjectStore, error) {
	if _, ok := mediaRules[kind]; !ok {
		return nil, domain.ErrNotFound
	}
	st := s.stores[kind]
	if st == nil {
		return nil, domain.ErrStorageUnavailable
	}
	return st, nil
}

// SetMedia mengganti gambar event milik penyelenggara. Boleh dilakukan pada
// status event apa pun, karena gambar tidak memengaruhi harga atau kursi.
//
// Urutannya: objek baru diunggah ke path acak, catatan di database diganti,
// lalu objek lama dihapus. Bila penyimpanan catatan gagal, objek baru dihapus
// lagi. Tidak ada transaksi database yang terbuka saat bucket dipanggil.
func (s *Service) SetMedia(ctx context.Context, organizerID, eventID string, kind MediaKind, b64 string) error {
	if _, err := s.owned(ctx, organizerID, eventID); err != nil {
		return err
	}
	st, err := s.store(kind)
	if err != nil {
		return err
	}
	mr, err := s.mediaRepo()
	if err != nil {
		return err
	}
	img, err := ParseImage(kind, b64)
	if err != nil {
		return err
	}
	ext := "jpg"
	if img.ContentType == "image/png" {
		ext = "png"
	}
	path := fmt.Sprintf("events/%s/%s.%s", eventID, idgen.UUID(), ext)
	if err := st.Put(ctx, path, img.ContentType, img.Data); err != nil {
		return fmt.Errorf("%w: %v", domain.ErrStorageUnavailable, err)
	}
	old, err := mr.SaveMedia(ctx, eventID, Media{Kind: kind, ObjectPath: path, ContentType: img.ContentType,
		Size: len(img.Data), Width: img.Width, Height: img.Height})
	if err != nil {
		s.removeObject(st, path)
		return err
	}
	s.eventChanged(ctx, eventID) // imageUrl dan venueMapUrl membawa versi baru
	if old != "" && old != path {
		s.removeObject(st, old)
	}
	return nil
}

// DeleteMedia menghapus gambar event. Untuk banner, banner lama di database
// ikut dihapus.
func (s *Service) DeleteMedia(ctx context.Context, organizerID, eventID string, kind MediaKind) error {
	if _, err := s.owned(ctx, organizerID, eventID); err != nil {
		return err
	}
	if _, ok := mediaRules[kind]; !ok {
		return domain.ErrNotFound
	}
	mr, err := s.mediaRepo()
	if err != nil {
		return err
	}
	old, err := mr.DeleteMedia(ctx, eventID, kind)
	if err != nil {
		return err
	}
	s.eventChanged(ctx, eventID)
	if old != "" {
		if st := s.stores[kind]; st != nil {
			s.removeObject(st, old)
		} else {
			s.log.Warn("objek gambar tidak dihapus karena bucket belum dikonfigurasi", "kind", kind, "path", old)
		}
	}
	return nil
}

// removeObject menghapus objek tanpa menggagalkan request. Objek yang gagal
// dihapus hanya menjadi sampah di bucket dan tidak lagi dirujuk siapa pun.
func (s *Service) removeObject(st ObjectStore, path string) {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	if err := st.Delete(ctx, path); err != nil {
		s.log.Warn("hapus objek gambar gagal", "path", path, "err", err)
	}
}

// Media menampilkan gambar event. Event tayang terlihat oleh semua orang;
// event lain hanya oleh penyelenggaranya (pratinjau sebelum diajukan). Selain
// itu dijawab ErrNotFound. public=true berarti respons boleh di-cache bersama.
func (s *Service) Media(ctx context.Context, viewerID, eventID string, kind MediaKind) (img Image, public bool, err error) {
	if _, ok := mediaRules[kind]; !ok {
		return Image{}, false, domain.ErrNotFound
	}
	e, err := s.repo.GetEvent(ctx, eventID)
	if err != nil {
		return Image{}, false, err
	}
	public = e.Status == domain.EventPublished
	if !public && (viewerID == "" || e.OrganizerID != viewerID) {
		return Image{}, false, domain.ErrNotFound
	}
	mr, err := s.mediaRepo()
	if err != nil {
		return Image{}, false, err
	}
	m, err := mr.GetMedia(ctx, eventID, kind)
	if errors.Is(err, domain.ErrNotFound) && kind == MediaBanner {
		img, err = mr.GetLegacyBanner(ctx, eventID)
		return img, public, err
	}
	if err != nil {
		return Image{}, false, err
	}
	st, err := s.store(kind)
	if err != nil {
		return Image{}, false, err
	}
	data, _, err := st.Get(ctx, m.ObjectPath)
	if err != nil {
		if errors.Is(err, domain.ErrNotFound) {
			return Image{}, false, err
		}
		return Image{}, false, fmt.Errorf("%w: %v", domain.ErrStorageUnavailable, err)
	}
	return Image{ContentType: m.ContentType, Data: data, Width: m.Width, Height: m.Height, UpdatedAt: m.UpdatedAt}, public, nil
}

// MediaURL membentuk alamat gambar yang berubah setiap kali gambar diganti,
// sehingga browser boleh menyimpan cache-nya lama tanpa menampilkan gambar lama.
func MediaURL(e domain.Event, kind MediaKind) string {
	switch kind {
	case MediaBanner:
		if e.BannerUpdatedAt != nil {
			return fmt.Sprintf("/api/events/%s/banner?v=%d", e.ID, e.BannerUpdatedAt.UnixMilli())
		}
	case MediaVenueMap:
		if e.VenueMapUpdatedAt != nil {
			return fmt.Sprintf("/api/events/%s/venue-map?v=%d", e.ID, e.VenueMapUpdatedAt.UnixMilli())
		}
	}
	return ""
}
