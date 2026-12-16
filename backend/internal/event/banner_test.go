package event

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"strings"
	"testing"
	"time"

	"ztix/internal/domain"
)

func pngBase64(t *testing.T, w, h int) string {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	img.Set(0, 0, color.RGBA{R: 15, G: 110, B: 95, A: 255})
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	return base64.StdEncoding.EncodeToString(buf.Bytes())
}

func jpegBase64(t *testing.T, w, h int) string {
	t.Helper()
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, image.NewRGBA(image.Rect(0, 0, w, h)), &jpeg.Options{Quality: 80}); err != nil {
		t.Fatal(err)
	}
	return base64.StdEncoding.EncodeToString(buf.Bytes())
}

func TestParseImageAcceptsPNGAndJPEG(t *testing.T) {
	b, err := ParseImage(MediaBanner, pngBase64(t, 1280, 800))
	if err != nil {
		t.Fatalf("PNG 16:10 sah harus diterima: %v", err)
	}
	if b.ContentType != "image/png" || b.Width != 1280 || b.Height != 800 || !bytes.HasPrefix(b.Data, []byte("\x89PNG")) {
		t.Fatalf("hasil PNG salah: %s %dx%d", b.ContentType, b.Width, b.Height)
	}
	b, err = ParseImage(MediaBanner, jpegBase64(t, 1600, 800))
	if err != nil {
		t.Fatalf("JPEG 2:1 sah harus diterima: %v", err)
	}
	if b.ContentType != "image/jpeg" {
		t.Fatalf("content type JPEG salah: %s", b.ContentType)
	}
	// Denah boleh berorientasi tegak selama sisi terpanjang minimal 1000 px.
	if _, err := ParseImage(MediaVenueMap, pngBase64(t, 800, 1200)); err != nil {
		t.Fatalf("denah tegak 800x1200 harus diterima: %v", err)
	}
}

// Gambar disimpan ulang oleh server, jadi segmen metadata seperti EXIF
// (yang bisa berisi lokasi GPS) tidak ikut tersimpan.
func TestParseImageStripsMetadata(t *testing.T) {
	raw, _ := base64.StdEncoding.DecodeString(jpegBase64(t, 1600, 800))
	marker := []byte("Exif\x00\x00GPS-RAHASIA")
	app1 := append([]byte{0xFF, 0xE1, 0x00, byte(len(marker) + 2)}, marker...)
	withExif := append(append(append([]byte{}, raw[:2]...), app1...), raw[2:]...)
	img, err := ParseImage(MediaBanner, base64.StdEncoding.EncodeToString(withExif))
	if err != nil {
		t.Fatalf("JPEG dengan EXIF harus tetap diterima: %v", err)
	}
	if bytes.Contains(img.Data, []byte("GPS-RAHASIA")) {
		t.Fatal("metadata EXIF masih ada setelah disimpan ulang")
	}
}

func TestParseImageRejectsBadInput(t *testing.T) {
	svg := base64.StdEncoding.EncodeToString([]byte(`<svg xmlns="http://www.w3.org/2000/svg"><script>alert(1)</script></svg>`))
	// Header PNG asli diikuti sampah: dikenali sebagai PNG tetapi decoder gagal.
	broken := base64.StdEncoding.EncodeToString(append([]byte("\x89PNG\r\n\x1a\n"), bytes.Repeat([]byte{0}, 32)...))
	oversize := base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{0xff}, mediaRules[MediaBanner].maxBytes+1))

	cases := []struct {
		name string
		kind MediaKind
		in   string
	}{
		{"kosong", MediaBanner, ""},
		{"bukan base64", MediaBanner, "!!!bukan-base64!!!"},
		{"svg", MediaBanner, svg},
		{"teks", MediaBanner, base64.StdEncoding.EncodeToString([]byte(strings.Repeat("halo ", 50)))},
		{"png rusak", MediaBanner, broken},
		{"banner terlalu sempit", MediaBanner, pngBase64(t, 1199, 600)},
		{"banner terlalu pendek", MediaBanner, pngBase64(t, 1200, 599)},
		{"banner persegi", MediaBanner, pngBase64(t, 1200, 1200)},
		{"banner terlalu lebar", MediaBanner, pngBase64(t, 2400, 1000)},
		{"banner terlalu besar", MediaBanner, oversize},
		{"denah terlalu kecil", MediaVenueMap, pngBase64(t, 999, 700)},
		{"denah terlalu tipis", MediaVenueMap, pngBase64(t, 1600, 300)},
		{"denah melebihi 4000", MediaVenueMap, pngBase64(t, 4001, 1000)},
	}
	for _, c := range cases {
		if _, err := ParseImage(c.kind, c.in); !errors.Is(err, domain.ErrInvalidInput) {
			t.Errorf("%s harus ditolak dengan ErrInvalidInput, dapat %v", c.name, err)
		}
	}
}

// mediaRepo menambah penyimpanan catatan gambar di memori pada ownerRepo.
type mediaRepo struct {
	ownerRepo
	media  map[string]Media
	legacy map[string]Image
}

func (r *mediaRepo) SaveMedia(_ context.Context, id string, m Media) (string, error) {
	k := id + "/" + string(m.Kind)
	old := r.media[k].ObjectPath
	m.UpdatedAt = time.Now()
	r.media[k] = m
	if m.Kind == MediaBanner {
		delete(r.legacy, id)
	}
	return old, nil
}

func (r *mediaRepo) DeleteMedia(_ context.Context, id string, kind MediaKind) (string, error) {
	k := id + "/" + string(kind)
	m, ok := r.media[k]
	_, legacy := r.legacy[id]
	if !ok && !(kind == MediaBanner && legacy) {
		return "", domain.ErrNotFound
	}
	delete(r.media, k)
	if kind == MediaBanner {
		delete(r.legacy, id)
	}
	return m.ObjectPath, nil
}

func (r *mediaRepo) GetMedia(_ context.Context, id string, kind MediaKind) (Media, error) {
	m, ok := r.media[id+"/"+string(kind)]
	if !ok {
		return Media{}, domain.ErrNotFound
	}
	return m, nil
}

func (r *mediaRepo) GetLegacyBanner(_ context.Context, id string) (Image, error) {
	b, ok := r.legacy[id]
	if !ok {
		return Image{}, domain.ErrNotFound
	}
	return b, nil
}

type memStore struct {
	objs    map[string][]byte
	failPut bool
}

func (m *memStore) Put(_ context.Context, key, _ string, data []byte) error {
	if m.failPut {
		return errors.New("bucket mati")
	}
	m.objs[key] = data
	return nil
}

func (m *memStore) Get(_ context.Context, key string) ([]byte, string, error) {
	d, ok := m.objs[key]
	if !ok {
		return nil, "", domain.ErrNotFound
	}
	return d, "", nil
}

func (m *memStore) Delete(_ context.Context, key string) error {
	delete(m.objs, key)
	return nil
}

func newMediaService(status domain.EventStatus) (*Service, *mediaRepo, *memStore, *memStore) {
	repo := &mediaRepo{
		ownerRepo: ownerRepo{ev: domain.Event{ID: "e1", OrganizerID: "org-a", Status: status}},
		media:     map[string]Media{},
		legacy:    map[string]Image{},
	}
	banners, maps := &memStore{objs: map[string][]byte{}}, &memStore{objs: map[string][]byte{}}
	s := NewService(repo, nil)
	s.UseMediaStores(map[MediaKind]ObjectStore{MediaBanner: banners, MediaVenueMap: maps}, nil)
	return s, repo, banners, maps
}

func TestMediaVisibilityAndObjectLifecycle(t *testing.T) {
	s, repo, banners, maps := newMediaService(domain.EventDraft)
	ctx := context.Background()
	img := pngBase64(t, 1280, 800)

	if err := s.SetMedia(ctx, "org-b", "e1", MediaBanner, img); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("penyelenggara lain tidak boleh mengganti banner, dapat %v", err)
	}
	if err := s.SetMedia(ctx, "org-a", "e1", MediaBanner, img); err != nil {
		t.Fatalf("pemilik harus bisa mengunggah banner: %v", err)
	}
	if len(banners.objs) != 1 || len(maps.objs) != 0 {
		t.Fatalf("banner harus masuk bucket banner saja: banner %d denah %d", len(banners.objs), len(maps.objs))
	}

	// Event draft: hanya pemilik yang bisa melihat, dan respons tidak boleh di-cache publik.
	if _, public, err := s.Media(ctx, "org-a", "e1", MediaBanner); err != nil || public {
		t.Fatalf("pemilik harus melihat banner draft (public=false), dapat public=%v err=%v", public, err)
	}
	for _, viewer := range []string{"", "org-b"} {
		if _, _, err := s.Media(ctx, viewer, "e1", MediaBanner); !errors.Is(err, domain.ErrNotFound) {
			t.Fatalf("viewer %q harus mendapat NotFound untuk draft, dapat %v", viewer, err)
		}
	}

	// Event tayang: semua orang boleh melihat.
	repo.ev.Status = domain.EventPublished
	if b, public, err := s.Media(ctx, "", "e1", MediaBanner); err != nil || !public || b.ContentType != "image/png" {
		t.Fatalf("banner event tayang harus publik, dapat public=%v err=%v", public, err)
	}

	// Mengganti banner menghapus objek lama.
	before := repo.media["e1/BANNER"].ObjectPath
	if err := s.SetMedia(ctx, "org-a", "e1", MediaBanner, pngBase64(t, 1600, 800)); err != nil {
		t.Fatal(err)
	}
	if _, still := banners.objs[before]; still || len(banners.objs) != 1 {
		t.Fatalf("objek lama harus dihapus saat banner diganti, isi bucket %d", len(banners.objs))
	}

	if err := s.DeleteMedia(ctx, "org-b", "e1", MediaBanner); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("penyelenggara lain tidak boleh menghapus banner, dapat %v", err)
	}
	if err := s.DeleteMedia(ctx, "org-a", "e1", MediaBanner); err != nil {
		t.Fatalf("pemilik harus bisa menghapus banner: %v", err)
	}
	if _, _, err := s.Media(ctx, "", "e1", MediaBanner); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("banner yang dihapus harus NotFound, dapat %v", err)
	}
	if len(banners.objs) != 0 {
		t.Fatalf("objek banner harus ikut terhapus, sisa %d", len(banners.objs))
	}
}

func TestMediaLegacyBannerAndStorageErrors(t *testing.T) {
	s, repo, banners, _ := newMediaService(domain.EventPublished)
	ctx := context.Background()

	// Banner lama (bytea) tetap tersaji walaupun belum ada catatan di bucket.
	repo.legacy["e1"] = Image{ContentType: "image/jpeg", Data: []byte{0xFF, 0xD8}}
	if b, _, err := s.Media(ctx, "", "e1", MediaBanner); err != nil || b.ContentType != "image/jpeg" {
		t.Fatalf("banner lama harus tetap tersaji: %v", err)
	}
	// Denah tidak punya jalur lama.
	if _, _, err := s.Media(ctx, "", "e1", MediaVenueMap); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("denah yang belum diunggah harus NotFound, dapat %v", err)
	}

	// Bucket gagal: unggahan ditolak tanpa catatan setengah jadi.
	banners.failPut = true
	if err := s.SetMedia(ctx, "org-a", "e1", MediaBanner, pngBase64(t, 1280, 800)); !errors.Is(err, domain.ErrStorageUnavailable) {
		t.Fatalf("bucket gagal harus ErrStorageUnavailable, dapat %v", err)
	}
	if _, ok := repo.media["e1/BANNER"]; ok {
		t.Fatal("catatan banner tidak boleh tersimpan bila unggah ke bucket gagal")
	}

	// Tanpa bucket sama sekali: unggah dijawab ErrStorageUnavailable.
	bare := NewService(repo, nil)
	if err := bare.SetMedia(ctx, "org-a", "e1", MediaVenueMap, pngBase64(t, 1600, 1200)); !errors.Is(err, domain.ErrStorageUnavailable) {
		t.Fatalf("tanpa bucket harus ErrStorageUnavailable, dapat %v", err)
	}
	if err := s.SetMedia(ctx, "org-a", "e1", MediaKind("LOGO"), pngBase64(t, 1600, 1200)); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("jenis gambar tidak dikenal harus NotFound, dapat %v", err)
	}
}

func TestMediaURLChangesWithUpdate(t *testing.T) {
	if got := MediaURL(domain.Event{ID: "e1"}, MediaBanner); got != "" {
		t.Fatalf("event tanpa banner harus tanpa URL, dapat %q", got)
	}
	t1 := time.UnixMilli(1_700_000_000_000)
	t2 := t1.Add(time.Second)
	u1 := MediaURL(domain.Event{ID: "e1", BannerUpdatedAt: &t1}, MediaBanner)
	u2 := MediaURL(domain.Event{ID: "e1", BannerUpdatedAt: &t2}, MediaBanner)
	if u1 != "/api/events/e1/banner?v=1700000000000" || u1 == u2 {
		t.Fatalf("URL banner harus berubah saat banner diganti: %q %q", u1, u2)
	}
	if got := MediaURL(domain.Event{ID: "e1", VenueMapUpdatedAt: &t1}, MediaVenueMap); got != "/api/events/e1/venue-map?v=1700000000000" {
		t.Fatalf("URL denah salah: %q", got)
	}
}
