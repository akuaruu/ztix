-- Akun petugas yang dibuat Event Partner, riwayat penugasan, dan log setiap
-- pindaian check-in (UC-13, US-08). Rinciannya di docs/database/schema.md.

-- Siapa yang membuat akun. Diisi untuk akun CHECKIN_STAFF yang dibuat Event
-- Partner lewat POST /api/organizer/events/{id}/staff/accounts.
ALTER TABLE users ADD COLUMN created_by uuid REFERENCES users(id) ON DELETE SET NULL;

-- Kapan dan oleh siapa petugas ditugaskan ke event.
ALTER TABLE event_staff
    ADD COLUMN assigned_at timestamptz NOT NULL DEFAULT now(),
    ADD COLUMN assigned_by uuid REFERENCES users(id) ON DELETE SET NULL;
-- Dipakai GET /api/checkin/events dan pemeriksaan sisa penugasan saat akses dicabut.
CREATE INDEX event_staff_user_idx ON event_staff (user_id);

-- Satu baris untuk setiap pindaian, termasuk yang ditolak, agar percobaan
-- memakai QR yang sama dua kali (AC-04) terlihat di monitoring. Token QR tidak
-- disimpan. ticket_id NULL untuk NOT_FOUND dan WRONG_EVENT, sehingga tiket
-- event lain tidak pernah terlihat oleh penyelenggara event ini.
CREATE TABLE checkin_logs (
    id          uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    event_id    uuid NOT NULL REFERENCES events(id) ON DELETE CASCADE,
    ticket_id   uuid REFERENCES tickets(id),
    staff_id    uuid NOT NULL REFERENCES users(id),
    outcome     text NOT NULL CHECK (outcome IN ('VALID','ALREADY_USED','WRONG_EVENT','NOT_FOUND')),
    created_at  timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX checkin_logs_event_idx ON checkin_logs (event_id, created_at DESC);
CREATE INDEX checkin_logs_staff_idx ON checkin_logs (event_id, staff_id);

-- Check-in yang sudah terjadi sebelum tabel ini ada ikut dicatat sebagai VALID.
INSERT INTO checkin_logs (event_id, ticket_id, staff_id, outcome, created_at)
SELECT t.event_id, c.ticket_id, c.staff_id, 'VALID', c.scanned_at
  FROM check_ins c JOIN tickets t ON t.id = c.ticket_id;

-- Daftar transaksi Event Partner disaring per event dan diurutkan dari yang terbaru.
CREATE INDEX orders_event_created_idx ON orders (event_id, created_at DESC);
-- Hitungan tiket per event untuk monitoring check-in.
CREATE INDEX tickets_event_status_idx ON tickets (event_id, status);
