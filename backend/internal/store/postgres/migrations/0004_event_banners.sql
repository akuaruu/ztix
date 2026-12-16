-- Banner event untuk kartu dan halaman detail. Gambar disimpan di database dan
-- disajikan dari origin ZTix sendiri, sehingga CSP img-src 'self' tidak perlu
-- dilonggarkan untuk host gambar luar. Rinciannya di docs/database/schema.md.
CREATE TABLE event_banners (
    event_id     uuid PRIMARY KEY REFERENCES events(id) ON DELETE CASCADE,
    content_type text NOT NULL CHECK (content_type IN ('image/jpeg','image/png')),
    data         bytea NOT NULL CHECK (octet_length(data) BETWEEN 1 AND 614400), -- maksimal 600 KiB
    width        int NOT NULL CHECK (width BETWEEN 1 AND 4000),
    height       int NOT NULL CHECK (height BETWEEN 1 AND 4000),
    updated_at   timestamptz NOT NULL DEFAULT now()
);
