-- Idempotensi pembuatan order dan checkout.
--
-- 1. order_idempotency_keys: satu Idempotency-Key per pembeli hanya bisa
--    menghasilkan satu order. Kunci diklaim di transaksi yang sama dengan hold,
--    sebelum order disisipkan, sehingga foreign key ke orders ditunda sampai commit.
CREATE TABLE order_idempotency_keys (
    buyer_id     uuid NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    idem_key     text NOT NULL CHECK (idem_key ~ '^[A-Za-z0-9_-]{16,128}$'),
    request_hash text NOT NULL,
    order_id     uuid NOT NULL REFERENCES orders(id) ON DELETE CASCADE DEFERRABLE INITIALLY DEFERRED,
    created_at   timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (buyer_id, idem_key)
);
CREATE INDEX order_idempotency_keys_order_idx ON order_idempotency_keys (order_id);

-- 2. payments.ready: baris PENDING dengan ready = false adalah reservasi yang
--    dibuat sebelum memanggil payment gateway. Index unik payments_one_pending_idx
--    (0001) membuat hanya satu checkout yang bisa memegang reservasi, sehingga
--    checkout paralel tidak membuat dua kode bayar. Baris lama dianggap sudah siap.
ALTER TABLE payments ADD COLUMN ready boolean NOT NULL DEFAULT true;
