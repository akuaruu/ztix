# Skema Database ZTix

Skema ini sama persis dengan seluruh migrasi di `backend/internal/store/postgres/migrations/`. Ada dua bentuk:

- [`schema.dbml`](schema.dbml) untuk dbdiagram.io. Buka https://dbdiagram.io, buat diagram baru, lalu tempel seluruh isi file. Tabel dikelompokkan menjadi akun, katalog, transaksi, dan tiket.
- Diagram Mermaid di bawah, yang langsung tampil di GitHub, GitLab, dan VS Code dengan ekstensi Markdown Preview Mermaid.

Kedua bentuk skema mengikuti tabel dan kolom setelah migrasi terakhir. Bila migrasi berubah, kedua file ini wajib ikut diperbarui.

## Diagram relasi

```mermaid
erDiagram
    users ||--o{ sessions : "punya"
    users ||--o{ events : "menyelenggarakan"
    users |o--o{ events : "meninjau"
    users ||--o{ layout_templates : "menyimpan"
    events ||--o{ zones : "terdiri dari"
    layout_templates |o--o{ zones : "disalin ke"
    zones ||--o{ seats : "berisi"
    users ||--o{ orders : "memesan"
    events ||--o{ orders : "untuk"
    zones ||--o{ orders : "di zona"
    orders ||--|{ order_items : "berisi"
    seats |o--o{ order_items : "dipesan lewat"
    orders ||--o{ payments : "dibayar lewat"
    order_items ||--o| tickets : "menerbitkan"
    orders ||--o{ tickets : "memiliki"
    events ||--o{ tickets : "untuk"
    tickets ||--o| check_ins : "dipakai di"
    users ||--o{ check_ins : "memindai"
    events ||--o{ event_staff : "menugaskan"
    users ||--o{ event_staff : "ditugaskan"
    users |o--o{ users : "membuat akun petugas"
    events ||--o{ checkin_logs : "mencatat"
    tickets |o--o{ checkin_logs : "dipindai"
    users ||--o{ checkin_logs : "memindai"
    events ||--o| event_banners : "bergambar"
    events ||--o{ event_media : "punya gambar"
    users ||--o{ order_idempotency_keys : "mengirim"
    orders ||--o{ order_idempotency_keys : "dirujuk"

    users {
        uuid id PK
        text name
        text email UK "unik lower(email)"
        text phone
        text role "BUYER, ORGANIZER, ADMIN, CHECKIN_STAFF"
        text password_hash "PBKDF2-SHA256"
        text organization_name
        boolean verified
        text google_subject "unik bila tidak kosong"
        uuid created_by FK "Event Partner pembuat akun petugas"
        timestamptz created_at
    }
    sessions {
        bytea token_hash PK "SHA-256 token cookie"
        uuid user_id FK
        text csrf_token
        timestamptz expires_at
        timestamptz created_at
    }
    events {
        uuid id PK
        uuid organizer_id FK
        uuid reviewed_by FK
        text title
        text venue_name
        text venue_map_url "tidak dipakai sejak 0006"
        timestamptz start_at
        timestamptz sales_start
        timestamptz sales_end
        text status "DRAFT, PENDING_REVIEW, PUBLISHED, FINISHED"
        int max_tickets_per_order "1 sampai 10"
        int hold_minutes "10 sampai 30, AS-04"
        boolean layout_locked "AS-08"
        int venue_capacity "kapasitas izin venue, 0007"
        timestamptz created_at
    }
    layout_templates {
        uuid id PK
        uuid organizer_id FK
        text name
        int rows
        int columns
        jsonb cells "grid R V . X S"
        timestamptz created_at
    }
    zones {
        uuid id PK
        uuid event_id FK
        text name
        text type "SEATED, STANDING"
        uuid copied_from_template FK
        int rows
        int columns
        bigint price_regular
        bigint price_vip
        int capacity
        int held_count
        int sold_count
        bigint price
        text stage_position "TOP, BOTTOM, LEFT, RIGHT, NONE"
        jsonb stage_areas "panggung di dalam grid, 0007"
    }
    seats {
        uuid id PK
        uuid zone_id FK
        text row_label
        int number
        int grid_row
        int grid_col
        text seat_class "REGULAR, VIP"
        text status "AVAILABLE, HELD, SOLD, BLOCKED"
        uuid held_by_order
        timestamptz held_until
    }
    orders {
        uuid id PK
        text code UK "ZTX-YYYYMMDD-XXXXXX"
        uuid buyer_id FK
        uuid event_id FK
        uuid zone_id FK
        text zone_type
        text status "AWAITING_PAYMENT, PAID, EXPIRED, FAILED, CANCELLED, NEEDS_REFUND, REFUNDED"
        int quantity
        bigint subtotal
        bigint service_fee
        bigint total
        text buyer_name
        text buyer_email
        text buyer_phone
        timestamptz hold_expires_at
        timestamptz created_at
        timestamptz updated_at
        text refund_ref "referensi refund Xendit, 0008"
        timestamptz refunded_at "0008"
    }
    order_items {
        uuid id PK
        uuid order_id FK
        uuid seat_id FK "NULL untuk zona berdiri"
        bigint price
    }
    payments {
        uuid id PK
        uuid order_id FK
        text method "BCA_VA, BNI_VA, BRI_VA, QRIS"
        text gateway_ref
        bigint amount
        text status "PENDING, SETTLEMENT, EXPIRE, DENY, CANCEL"
        jsonb instruction
        timestamptz expires_at
        timestamptz paid_at
        timestamptz created_at
        boolean ready "false selama tagihan dibuat"
    }
    order_idempotency_keys {
        uuid buyer_id PK, FK
        text idem_key PK "16 sampai 128 karakter"
        text request_hash "SHA-256 isi pesanan"
        uuid order_id FK "deferrable"
        timestamptz created_at
    }
    payment_notifications {
        bigserial id PK
        text order_code
        text transaction_status
        boolean signature_valid
        jsonb payload
        timestamptz received_at
    }
    tickets {
        uuid id PK
        uuid order_item_id FK, UK
        uuid order_id FK
        uuid event_id FK
        text zone_name
        text seat_label
        text qr_token UK "256 bit acak"
        text status "ACTIVE, USED, CANCELLED"
        timestamptz issued_at
        timestamptz checked_in_at
    }
    check_ins {
        uuid id PK
        uuid ticket_id FK, UK
        uuid staff_id FK
        timestamptz scanned_at
    }
    event_staff {
        uuid event_id PK, FK
        uuid user_id PK, FK
        timestamptz assigned_at
        uuid assigned_by FK
    }
    checkin_logs {
        uuid id PK
        uuid event_id FK
        uuid ticket_id FK "NULL untuk NOT_FOUND dan WRONG_EVENT"
        uuid staff_id FK
        text outcome "VALID, ALREADY_USED, WRONG_EVENT, NOT_FOUND"
        timestamptz created_at
    }
    event_banners {
        uuid event_id PK, FK
        text content_type "image/jpeg atau image/png"
        bytea data "1 B sampai 600 KB"
        int width
        int height
        timestamptz updated_at
    }
    event_media {
        uuid event_id PK, FK
        text kind PK "BANNER, VENUE_MAP"
        text object_path "letak objek di bucket"
        text content_type "image/jpeg atau image/png"
        int size_bytes
        int width
        int height
        timestamptz updated_at
    }
    audit_logs {
        bigserial id PK
        uuid actor_id
        text action
        text target
        jsonb detail
        timestamptz created_at
    }
```

`payment_notifications` dan `audit_logs` sengaja tidak punya foreign key. Notifikasi dengan `order_id` palsu tetap harus tercatat, dan jejak audit tidak boleh hilang ketika data yang dirujuknya dihapus.

## Petugas dan log check-in (migrasi 0003)

Migrasi `0003_staff_and_checkin_logs.sql` menambah data yang dibutuhkan halaman petugas dan monitoring check-in Event Partner (US-08). Isinya sebagai berikut:

- **Kolom `users.created_by`** mencatat Event Partner yang membuat akun `CHECKIN_STAFF` lewat `POST /api/organizer/events/{id}/staff/accounts`. Kolom ini kosong untuk akun yang mendaftar sendiri atau dibuat lewat seed. Pembuatan akun juga dicatat di `audit_logs` dengan aksi `staff.create`.
- **Kolom `event_staff.assigned_at` dan `assigned_by`** mencatat kapan dan oleh siapa petugas ditugaskan. Baris lama mendapat waktu migrasi sebagai `assigned_at`. Mencabut akses menghapus baris penugasan, sedangkan akun dan riwayat pindaiannya tetap ada. Pencabutan dicatat di `audit_logs` sebagai `staff.remove`.
- **Tabel `checkin_logs`** mencatat setiap pindaian, termasuk yang ditolak. Berbeda dengan `check_ins` yang hanya berisi satu baris per tiket yang berhasil masuk, tabel ini menampung percobaan memakai QR yang sama dua kali (AC-04), tiket event lain, dan QR yang tidak dikenal. Token QR tidak pernah disimpan. `ticket_id` dikosongkan untuk `WRONG_EVENT` dan `NOT_FOUND`, sehingga tiket milik event lain tidak pernah terlihat oleh penyelenggara event ini. Log ditulis dalam transaksi yang sama dengan update tiket, jadi jumlah log `VALID` selalu sama dengan jumlah tiket `USED`.
- **Backfill.** Baris `check_ins` yang sudah ada saat migrasi dijalankan ikut disalin ke `checkin_logs` sebagai `VALID`.
- **Indeks baru:** `event_staff (user_id)` untuk daftar event petugas, `checkin_logs (event_id, created_at DESC)` dan `(event_id, staff_id)` untuk monitoring, `orders (event_id, created_at DESC)` untuk daftar transaksi Event Partner, serta `tickets (event_id, status)` untuk hitungan tiket per event.

`check_ins` tetap dipertahankan karena constraint `UNIQUE (ticket_id)` di tabel itu adalah pengaman terakhir terhadap tiket yang dipakai dua kali.

## Banner event (migrasi 0004)

Migrasi `0004_event_banners.sql` menambah tabel `event_banners` untuk gambar sampul yang tampil di kartu event dan halaman detail. Satu event paling banyak punya satu banner, sehingga `event_id` sekaligus menjadi primary key, dan banner ikut terhapus bila event dihapus (`ON DELETE CASCADE`).

Gambar disimpan sebagai `bytea` di database, bukan di penyimpanan berkas eksternal. Alasannya, CSP ZTix hanya mengizinkan gambar dari origin sendiri, ukuran banner dibatasi kecil (frontend memperkecilnya ke lebar 1600 piksel dalam JPEG, biasanya 100 sampai 300 KB), dan deployment tidak perlu layanan tambahan. Bila jumlah event kelak sangat besar, isi tabel ini bisa dipindah ke object storage tanpa mengubah kontrak API, karena klien hanya mengenal `imageUrl`.

Kolom `updated_at` dipakai sebagai penanda versi di `imageUrl` (`?v=<milidetik>`), sehingga browser boleh menyimpan cache banner selama setahun tanpa menampilkan gambar lama. Kolom `width` dan `height` diisi server dari hasil decoder, bukan dari klien.

Migrasi ini tidak menambah kolom harga. `minPrice` pada respons event dihitung saat dibaca, dari harga zona berdiri dan harga kelas kursi yang masih punya kursi bukan `BLOCKED`, agar tidak ada nilai turunan yang bisa basi.

## Idempotensi pesanan dan pembayaran (migrasi 0005)

Migrasi `0005_idempotency.sql` menutup dua celah pada transaksi. Yang pertama, `POST /api/orders` yang terkirim dua kali (klik ganda atau percobaan ulang setelah koneksi putus) dulu membuat dua order dan menahan kursi atau kuota dua kali. Yang kedua, dua checkout bersamaan untuk order yang sama bisa sama-sama memanggil Xendit, sehingga pembeli mendapat dua tagihan.

- **Tabel `order_idempotency_keys`** menyimpan header `Idempotency-Key` per pembeli bersama hash isi pesanan dan ID order yang dihasilkan. Kunci diklaim dengan `INSERT ... ON CONFLICT DO NOTHING` di transaksi yang sama dengan hold, sebelum kursi atau kuota disentuh. Permintaan kedua yang datang bersamaan menunggu transaksi pertama selesai, lalu tidak menahan apa pun dan menerima order yang sudah ada. Bila hold gagal, transaksi dibatalkan dan klaim ikut hilang, sehingga kunci yang sama boleh dicoba lagi. Foreign key ke `orders` dibuat `DEFERRABLE INITIALLY DEFERRED` karena kunci diklaim sebelum baris order dibuat.
- **Kolom `payments.ready`** membedakan baris cadangan (`false`) dari tagihan yang sudah jadi (`true`). Checkout lebih dulu memasukkan baris cadangan berstatus `PENDING`; partial unique index `payments_one_pending_idx` menjamin hanya satu permintaan yang menang, dan hanya pemenang yang memanggil Xendit di luar transaksi database. Permintaan lain menerima `PAYMENT_IN_PROGRESS` sampai baris menjadi `ready`. Bila Xendit gagal, cadangan dihapus. Cadangan yang tertinggal lebih dari satu menit (misalnya proses mati di tengah jalan) boleh diambil alih. Baris lama mendapat nilai bawaan `true`.

## Gambar event di bucket dan posisi panggung (migrasi 0006)

Migrasi `0006_event_media_stage.sql` memindahkan penyimpanan gambar baru ke bucket Supabase Storage yang privat. Tabel `event_media` hanya mencatat letak objek (`object_path`), jenis berkas, ukuran, dan dimensi untuk banner (`BANNER`) dan denah venue (`VENUE_MAP`), dengan primary key `(event_id, kind)` sehingga satu event paling banyak punya satu gambar per jenis. Isi gambar tetap disajikan ulang oleh backend dari origin ZTix, jadi CSP `img-src 'self'` tidak dilonggarkan dan gambar event draft tetap hanya terlihat oleh penyelenggaranya. Nama objek dibuat acak oleh server (`events/<event_id>/<uuid>.jpg`), sehingga menimpa gambar tidak pernah mengenai cache lama.

Tabel `event_banners` tidak dihapus. Banner lama di sana tetap tampil sampai penyelenggara mengunggah ulang, lalu barisnya dihapus dalam transaksi yang sama dengan pencatatan di `event_media`. Kolom `events.venue_map_url` juga dibiarkan agar migrasi tidak menghapus data, tetapi aplikasi tidak lagi membaca atau mengisinya karena alamat gambar luar diblokir CSP.

Kolom `zones.stage_position` menyimpan sisi grid tempat panggung berada (`TOP`, `BOTTOM`, `LEFT`, `RIGHT`, atau `NONE`), dengan nilai bawaan `TOP` untuk zona yang sudah ada. Peta kursi pembeli dan editor layout menggambar panggung di sisi tersebut, sehingga bentuk venue yang panggungnya di samping atau di belakang tetap tergambar dengan benar.

## Panggung di dalam grid dan kapasitas izin venue (migrasi 0007)

Migrasi `0007_stage_areas_venue_capacity.sql` menambah dua kolom. Kolom `zones.stage_areas` menyimpan panggung yang berada di dalam grid zona kursi, misalnya panggung tengah, catwalk, atau panggung kedua. Penyelenggara menggambarnya dengan sel `S` di layout; sel itu tidak menjadi kursi dan tidak diberi nomor, lalu backend menggabungkan sel S yang bersambung menjadi daftar persegi `{row, col, rows, cols}`. Bentuk T menjadi dua persegi, dan jumlahnya dibatasi 10 persegi per zona lewat `CHECK` agar layout tetap terbaca. Kursi tetap disimpan di `seats`, sehingga kolom ini hanya dipakai untuk menggambar peta kursi.

Kolom `events.venue_capacity` menyimpan kapasitas izin venue dan wajib diisi saat event baru dibuat. Setiap kali zona ditambahkan, backend mengunci baris event dengan `SELECT ... FOR UPDATE`, menjumlahkan semua kursi (termasuk yang diblokir, karena bisa dibuka lagi) dengan kuota zona berdiri, lalu menolak zona yang membuat totalnya melebihi kapasitas. Penguncian ini mencegah dua zona yang ditambahkan bersamaan sama-sama lolos memakai sisa kapasitas yang sama. Event yang dibuat sebelum migrasi ini bernilai `NULL` dan tidak divalidasi.

## Refund selesai dan event Selesai (migrasi 0008)

Migrasi `0008_refund_and_event_finish.sql` menambah status `REFUNDED` ke constraint `orders_status_check`, beserta kolom `orders.refund_ref` dan `orders.refunded_at`. Admin mengembalikan dana order `NEEDS_REFUND` lewat dashboard Xendit di luar sistem, lalu menandainya di halaman admin dengan nomor referensi refund dari Xendit. Perubahan status memakai `SELECT ... FOR UPDATE` dan UPDATE bersyarat `WHERE status = 'NEEDS_REFUND'`, lalu dicatat di `audit_logs` dengan aksi `order.refunded`. Constraint `orders_refund_recorded_check` memastikan setiap order `REFUNDED` punya referensi dan waktu refund, sehingga rekonsiliasi dengan laporan Xendit selalu bisa dilakukan.

Migrasi yang sama menambah partial index `events_published_start_idx` untuk EventFinishJob, yang mengubah event `PUBLISHED` menjadi `FINISHED` setelah `start_at` ditambah `EVENT_FINISH_AFTER` lewat. Perubahan ini dicatat di `audit_logs` dengan aksi `event.finish` dan `actor_id` kosong, karena pelakunya Timer Sistem.

## Constraint yang menjaga aturan bisnis

Constraint ini adalah pengaman terakhir. Kalaupun ada bug di kode aplikasi, database tetap menolak keadaan yang melanggar aturan.

| Tabel | Constraint | Aturan yang dijaga |
| --- | --- | --- |
| `zones` | `CHECK (held_count + sold_count <= capacity)` | Kuota zona berdiri tidak bisa terlampaui (NFR-01) |
| `seats` | `CHECK ((status = 'HELD') = (held_by_order IS NOT NULL AND held_until IS NOT NULL) OR status = 'SOLD')` | Kursi yang ditahan selalu punya pemilik dan batas waktu |
| `seats` | `UNIQUE (zone_id, row_label, number)`, `UNIQUE (zone_id, grid_row, grid_col)` | Nomor kursi dan posisi grid tidak ganda |
| `events` | `CHECK (hold_minutes BETWEEN 10 AND 30)` | Durasi hold sesuai AS-04 |
| `events` | `CHECK (sales_start < sales_end)` | Periode penjualan masuk akal |
| `orders` | `CHECK (quantity BETWEEN 1 AND 10)` | Batas atas tiket per order |
| `users` | `UNIQUE (google_subject) WHERE google_subject <> ''` | Satu identitas Google hanya terhubung ke satu akun |
| `payments` | `UNIQUE (order_id) WHERE status = 'PENDING'` | Checkout ganda tidak membuat dua kode bayar |
| `tickets` | `UNIQUE (order_item_id)`, `UNIQUE (qr_token)` | Satu item satu tiket, QR tidak ganda |
| `check_ins` | `UNIQUE (ticket_id)` | Satu tiket hanya sekali masuk (FR-14, AC-04) |
| `checkin_logs` | `CHECK (outcome IN ('VALID','ALREADY_USED','WRONG_EVENT','NOT_FOUND'))` | Hasil pindaian hanya salah satu dari empat nilai yang dikenal frontend |
| `event_banners` | `CHECK (content_type IN ('image/jpeg','image/png'))`, `CHECK (octet_length(data) BETWEEN 1 AND 614400)`, `CHECK (width/height BETWEEN 1 AND 4000)` | Banner hanya JPEG atau PNG berukuran wajar, SVG tidak pernah tersimpan |
| `event_media` | `CHECK (object_path ~ '^events/<uuid>/<uuid>\.(jpg\|png)$')`, `CHECK (content_type IN (...))`, `CHECK (size_bytes BETWEEN 1 AND 4194304)` | Path objek selalu buatan server, bukan nama berkas pengguna |
| `order_idempotency_keys` | `PRIMARY KEY (buyer_id, idem_key)` | Satu kunci idempotensi hanya menghasilkan satu order per pembeli |
| `zones` | `CHECK (stage_position IN ('TOP','BOTTOM','LEFT','RIGHT','NONE'))` | Posisi panggung hanya salah satu nilai yang dikenal frontend |
| `zones` | `CHECK (jsonb_typeof(stage_areas) = 'array' AND jsonb_array_length(stage_areas) <= 10)` | Panggung di dalam grid selalu berupa daftar persegi yang jumlahnya wajar |
| `events` | `CHECK (venue_capacity IS NULL OR venue_capacity BETWEEN 1 AND 1000000)` | Kapasitas izin venue masuk akal; batas total zona dijaga backend dengan kunci baris event |
| `orders` | `CHECK (status <> 'REFUNDED' OR (refund_ref <> '' AND refunded_at IS NOT NULL))` | Order yang ditandai sudah direfund selalu punya nomor referensi dan waktu refund |

## Pemetaan ke Domain Class Diagram

| Class di laporan | Tabel | Catatan |
| --- | --- | --- |
| User, Buyer, Organizer, Admin, CheckInStaff | `users` | Generalization disimpan dalam satu tabel dengan kolom `role` |
| Event | `events` | |
| Zone, SeatedZone, StandingZone | `zones` | Satu tabel dengan kolom `type`. Kolom grid dan harga Reguler/VIP untuk SEATED, kolom kuota untuk STANDING |
| Seat | `seats` | |
| LayoutTemplate | `layout_templates` | Disalin saat dipakai (AS-03) |
| Order | `orders` | Data pemesan disimpan di order, tidak di profil pengguna |
| OrderItem | `order_items` | `seat_id` kosong untuk zona berdiri (multiplicity 0..1) |
| Payment | `payments` | Satu order bisa punya beberapa percobaan bayar, paling banyak satu yang PENDING |
| Ticket | `tickets` | `zone_name` dan `seat_label` disalin agar tiket tetap terbaca walau zona berubah nama |
| CheckIn | `check_ins` | |
| (desain) | `sessions`, `event_staff`, `checkin_logs`, `event_banners`, `event_media`, `order_idempotency_keys`, `payment_notifications`, `audit_logs` | Tabel pendukung yang tidak ada di domain class diagram |

Penjelasan mesin status order dan kursi ada di [`../system-design/02-model-data.md`](../system-design/02-model-data.md).
