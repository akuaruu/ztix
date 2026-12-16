-- ZTix: skema awal. Mengikuti Domain Class Diagram (laporan UTS, Gambar 7.1).
-- Butuh PostgreSQL 13+ (gen_random_uuid bawaan).

CREATE TABLE users (
    id            uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    name          text NOT NULL,
    email         text NOT NULL,
    phone         text NOT NULL DEFAULT '',
    role          text NOT NULL CHECK (role IN ('BUYER','ORGANIZER','ADMIN','CHECKIN_STAFF')),
    password_hash text NOT NULL,
    organization_name text NOT NULL DEFAULT '',
    verified      boolean NOT NULL DEFAULT false,
    created_at    timestamptz NOT NULL DEFAULT now()
);
CREATE UNIQUE INDEX users_email_lower_uq ON users (lower(email));

-- Session disimpan di server. Yang disimpan hanya hash token, bukan token aslinya.
CREATE TABLE sessions (
    token_hash  bytea PRIMARY KEY,
    user_id     uuid NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    csrf_token  text NOT NULL,
    expires_at  timestamptz NOT NULL,
    created_at  timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX sessions_user_idx ON sessions (user_id);

CREATE TABLE events (
    id            uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    organizer_id  uuid NOT NULL REFERENCES users(id),
    reviewed_by   uuid REFERENCES users(id),
    title         text NOT NULL,
    venue_name    text NOT NULL,
    venue_map_url text NOT NULL DEFAULT '',
    start_at      timestamptz NOT NULL,
    sales_start   timestamptz NOT NULL,
    sales_end     timestamptz NOT NULL,
    status        text NOT NULL DEFAULT 'DRAFT'
                  CHECK (status IN ('DRAFT','PENDING_REVIEW','PUBLISHED','FINISHED')),
    max_tickets_per_order int NOT NULL DEFAULT 4 CHECK (max_tickets_per_order BETWEEN 1 AND 10),
    hold_minutes  int NOT NULL DEFAULT 15 CHECK (hold_minutes BETWEEN 10 AND 30), -- AS-04
    layout_locked boolean NOT NULL DEFAULT false,                                  -- AS-08
    created_at    timestamptz NOT NULL DEFAULT now(),
    CHECK (sales_start < sales_end)
);

CREATE TABLE layout_templates (
    id            uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    organizer_id  uuid NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    name          text NOT NULL,
    rows          int NOT NULL CHECK (rows BETWEEN 1 AND 100),
    columns       int NOT NULL CHECK (columns BETWEEN 1 AND 100),
    cells         jsonb NOT NULL, -- definisi sel grid (lihat docs/system-design/02)
    created_at    timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE zones (
    id            uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    event_id      uuid NOT NULL REFERENCES events(id) ON DELETE CASCADE,
    name          text NOT NULL,
    type          text NOT NULL CHECK (type IN ('SEATED','STANDING')),
    copied_from_template uuid REFERENCES layout_templates(id) ON DELETE SET NULL,
    -- SEATED
    rows          int NOT NULL DEFAULT 0,
    columns       int NOT NULL DEFAULT 0,
    price_regular bigint NOT NULL DEFAULT 0 CHECK (price_regular >= 0),
    price_vip     bigint NOT NULL DEFAULT 0 CHECK (price_vip >= 0),
    -- STANDING
    capacity      int NOT NULL DEFAULT 0 CHECK (capacity >= 0),
    held_count    int NOT NULL DEFAULT 0 CHECK (held_count >= 0),
    sold_count    int NOT NULL DEFAULT 0 CHECK (sold_count >= 0),
    price         bigint NOT NULL DEFAULT 0 CHECK (price >= 0),
    -- Kuota tidak boleh terlampaui (NFR-01, kasus K7 pada elicitation).
    CHECK (held_count + sold_count <= capacity)
);
CREATE INDEX zones_event_idx ON zones (event_id);

CREATE TABLE seats (
    id            uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    zone_id       uuid NOT NULL REFERENCES zones(id) ON DELETE CASCADE,
    row_label     text NOT NULL,
    number        int NOT NULL,
    grid_row      int NOT NULL,
    grid_col      int NOT NULL,
    seat_class    text NOT NULL CHECK (seat_class IN ('REGULAR','VIP')),
    status        text NOT NULL DEFAULT 'AVAILABLE'
                  CHECK (status IN ('AVAILABLE','HELD','SOLD','BLOCKED')),
    held_by_order uuid,
    held_until    timestamptz,
    UNIQUE (zone_id, row_label, number),
    UNIQUE (zone_id, grid_row, grid_col),
    -- Kursi HELD wajib punya pemilik hold dan batas waktu.
    CHECK ((status = 'HELD') = (held_by_order IS NOT NULL AND held_until IS NOT NULL)
           OR status = 'SOLD')
);
CREATE INDEX seats_zone_idx ON seats (zone_id);
CREATE INDEX seats_held_by_idx ON seats (held_by_order) WHERE held_by_order IS NOT NULL;

CREATE TABLE orders (
    id              uuid PRIMARY KEY,
    code            text NOT NULL UNIQUE,
    buyer_id        uuid NOT NULL REFERENCES users(id),
    event_id        uuid NOT NULL REFERENCES events(id),
    zone_id         uuid NOT NULL REFERENCES zones(id),
    zone_type       text NOT NULL CHECK (zone_type IN ('SEATED','STANDING')),
    status          text NOT NULL CHECK (status IN
                    ('AWAITING_PAYMENT','PAID','EXPIRED','FAILED','CANCELLED','NEEDS_REFUND')),
    quantity        int NOT NULL CHECK (quantity BETWEEN 1 AND 10),
    subtotal        bigint NOT NULL,
    service_fee     bigint NOT NULL,
    total           bigint NOT NULL,
    buyer_name      text NOT NULL DEFAULT '',
    buyer_email     text NOT NULL DEFAULT '',
    buyer_phone     text NOT NULL DEFAULT '',
    hold_expires_at timestamptz NOT NULL,
    created_at      timestamptz NOT NULL DEFAULT now(),
    updated_at      timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX orders_buyer_idx ON orders (buyer_id);
-- Dipakai HoldExpiryJob untuk mencari hold yang sudah lewat.
CREATE INDEX orders_awaiting_expiry_idx ON orders (hold_expires_at) WHERE status = 'AWAITING_PAYMENT';

CREATE TABLE order_items (
    id        uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    order_id  uuid NOT NULL REFERENCES orders(id) ON DELETE CASCADE,
    seat_id   uuid REFERENCES seats(id), -- NULL untuk zona berdiri (multiplicity 0..1)
    price     bigint NOT NULL
);
CREATE INDEX order_items_order_idx ON order_items (order_id);

CREATE TABLE payments (
    id           uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    order_id     uuid NOT NULL REFERENCES orders(id),
    method       text NOT NULL,
    gateway_ref  text NOT NULL DEFAULT '',
    amount       bigint NOT NULL,
    status       text NOT NULL DEFAULT 'PENDING'
                 CHECK (status IN ('PENDING','SETTLEMENT','EXPIRE','DENY','CANCEL')),
    instruction  jsonb NOT NULL DEFAULT '{}'::jsonb,
    expires_at   timestamptz NOT NULL,
    paid_at      timestamptz,
    created_at   timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX payments_order_idx ON payments (order_id);
-- Paling banyak satu pembayaran PENDING per order, sehingga checkout ganda tidak membuat dua kode bayar.
CREATE UNIQUE INDEX payments_one_pending_idx ON payments (order_id) WHERE status = 'PENDING';

-- Log notifikasi mentah dari payment gateway untuk audit.
CREATE TABLE payment_notifications (
    id           bigserial PRIMARY KEY,
    order_code   text NOT NULL,
    transaction_status text NOT NULL,
    signature_valid boolean NOT NULL,
    payload      jsonb NOT NULL,
    received_at  timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE tickets (
    id             uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    order_item_id  uuid NOT NULL UNIQUE REFERENCES order_items(id), -- 1 item -> 0..1 tiket
    order_id       uuid NOT NULL REFERENCES orders(id),
    event_id       uuid NOT NULL REFERENCES events(id),
    zone_name      text NOT NULL,
    seat_label     text NOT NULL DEFAULT '',
    qr_token       text NOT NULL UNIQUE,
    status         text NOT NULL DEFAULT 'ACTIVE' CHECK (status IN ('ACTIVE','USED','CANCELLED')),
    issued_at      timestamptz NOT NULL DEFAULT now(),
    checked_in_at  timestamptz
);
CREATE INDEX tickets_order_idx ON tickets (order_id);

CREATE TABLE check_ins (
    id          uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    ticket_id   uuid NOT NULL UNIQUE REFERENCES tickets(id), -- satu tiket hanya sekali (FR-14)
    staff_id    uuid NOT NULL REFERENCES users(id),
    scanned_at  timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE event_staff (
    event_id  uuid NOT NULL REFERENCES events(id) ON DELETE CASCADE,
    user_id   uuid NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    PRIMARY KEY (event_id, user_id)
);

-- Jejak audit untuk aksi sensitif (approve event, refund, ubah layout).
CREATE TABLE audit_logs (
    id         bigserial PRIMARY KEY,
    actor_id   uuid,
    action     text NOT NULL,
    target     text NOT NULL,
    detail     jsonb NOT NULL DEFAULT '{}'::jsonb,
    created_at timestamptz NOT NULL DEFAULT now()
);
