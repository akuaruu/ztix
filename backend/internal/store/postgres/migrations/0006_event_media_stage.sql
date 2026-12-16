-- Gambar event (banner dan denah venue) disimpan di bucket Supabase Storage
-- yang privat, sedangkan tabel ini hanya mencatat letak objek dan ukurannya.
-- Gambar tetap disajikan ulang oleh backend dari origin ZTix, sehingga CSP
-- img-src 'self' tidak perlu dilonggarkan dan gambar event draft tidak bisa
-- dilihat orang lain. Banner lama di event_banners (bytea) tetap dibaca
-- sampai penyelenggara mengunggah ulang, lalu barisnya dihapus.
CREATE TABLE event_media (
    event_id     uuid NOT NULL REFERENCES events(id) ON DELETE CASCADE,
    kind         text NOT NULL CHECK (kind IN ('BANNER','VENUE_MAP')),
    object_path  text NOT NULL CHECK (object_path ~ '^events/[0-9a-f-]{36}/[0-9a-f-]{36}\.(jpg|png)$'),
    content_type text NOT NULL CHECK (content_type IN ('image/jpeg','image/png')),
    size_bytes   int NOT NULL CHECK (size_bytes BETWEEN 1 AND 4194304),
    width        int NOT NULL CHECK (width BETWEEN 1 AND 4000),
    height       int NOT NULL CHECK (height BETWEEN 1 AND 4000),
    updated_at   timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (event_id, kind)
);

-- Posisi panggung relatif terhadap grid zona kursi, agar peta kursi digambar
-- sesuai bentuk venue. Zona berdiri tidak memakainya.
ALTER TABLE zones ADD COLUMN stage_position text NOT NULL DEFAULT 'TOP'
    CHECK (stage_position IN ('TOP','BOTTOM','LEFT','RIGHT','NONE'));
