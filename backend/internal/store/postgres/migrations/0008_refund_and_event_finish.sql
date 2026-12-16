-- T1, W-03: admin menandai order NEEDS_REFUND sebagai sudah direfund setelah
-- dana dikembalikan lewat dashboard Xendit. Nomor referensi refund disimpan
-- agar bisa dicocokkan saat rekonsiliasi.

ALTER TABLE orders DROP CONSTRAINT IF EXISTS orders_status_check;
ALTER TABLE orders ADD CONSTRAINT orders_status_check CHECK (status IN
    ('AWAITING_PAYMENT','PAID','EXPIRED','FAILED','CANCELLED','NEEDS_REFUND','REFUNDED'));

ALTER TABLE orders ADD COLUMN IF NOT EXISTS refund_ref  text NOT NULL DEFAULT '';
ALTER TABLE orders ADD COLUMN IF NOT EXISTS refunded_at timestamptz;

-- Order yang sudah direfund wajib punya referensi dan waktu refund.
ALTER TABLE orders DROP CONSTRAINT IF EXISTS orders_refund_recorded_check;
ALTER TABLE orders ADD CONSTRAINT orders_refund_recorded_check
    CHECK (status <> 'REFUNDED' OR (refund_ref <> '' AND refunded_at IS NOT NULL));

-- Job penanda event Selesai mencari event tayang yang sudah lewat.
CREATE INDEX IF NOT EXISTS events_published_start_idx ON events (start_at) WHERE status = 'PUBLISHED';
