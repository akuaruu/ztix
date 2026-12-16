# 03. Hold dan Konkurensi

Bagian ini adalah inti ZTix. Tujuannya memenuhi NFR-01 (satu kursi tidak boleh ditahan atau terjual ke dua order) dan NFR-03 (kursi kembali tersedia paling lambat 60 detik setelah hold habis), tanpa membuat sistem lambat saat war tiket.

## Parameter hold

| Parameter | Nilai | Sumber |
| --- | --- | --- |
| Durasi hold bawaan | 15 menit | AS-04, dari perbandingan platform pada laporan 3.3 |
| Rentang yang boleh diatur penyelenggara | 10–30 menit | AS-04, constraint `CHECK (hold_minutes BETWEEN 10 AND 30)` |
| Batas bayar di gateway | Sisa waktu hold, dibulatkan ke bawah per menit | AS-05, `Order.RemainingHoldMinutes` |
| Interval HoldExpiryJob | 30 detik (maksimal 60 detik, divalidasi saat start) | NFR-03 |
| Batas tiket per order | Bawaan 4, rentang 1–10 | FR-03, FR-09 |

Batas bayar sengaja dibulatkan ke bawah. Dengan begitu kode bayar selalu kedaluwarsa sebelum atau tepat saat hold habis, sehingga kasus "sudah bayar tapi kursi sudah dilepas" menjadi jarang. Kasus itu tetap ditangani, karena notifikasi dari gateway bisa terlambat (lihat 04-pembayaran.md).

Peta kursi yang dilihat pembeli boleh berasal dari cache Redis dengan TTL 2 detik (08-cache-redis.md), tetapi keputusan hold tidak pernah membaca cache. Algoritma di bawah selalu berjalan di PostgreSQL, dan cache peta kursi dihapus setelah hold, pembayaran, atau pelepasan commit.

## Algoritma hold kursi

`SeatRepository.HoldIfAvailable` dijalankan di dalam transaksi `READ COMMITTED` milik `OrderService.CreateOrder`.

```sql
-- 1. Kunci baris kursi yang diminta, URUT berdasarkan id.
SELECT id FROM seats WHERE zone_id = $1 AND id = ANY($2) ORDER BY id FOR UPDATE;

-- 2. Ubah hanya kursi yang tersedia, atau yang hold-nya sudah lewat (lazy expiry).
UPDATE seats SET status = 'HELD', held_by_order = $3, held_until = $4
 WHERE zone_id = $1 AND id = ANY($2)
   AND (status = 'AVAILABLE' OR (status = 'HELD' AND held_until <= now()));
```

Setelah itu `SeatInventory.Hold` membandingkan jumlah baris yang berubah dengan jumlah kursi yang diminta. Kalau kurang, `OrderService` mengembalikan `SeatUnavailableError`, transaksi di-rollback, dan **tidak ada satu kursi pun yang tertahan** (FR-09, AC-01).

Ada tiga alasan di balik langkah ini.

1. **Kunci berurutan mencegah deadlock.** Kalau pembeli X memilih [A1, A2] dan pembeli Y memilih [A2, A1] pada saat yang sama, keduanya tetap mengunci A1 lebih dulu. Tanpa `ORDER BY id`, keduanya bisa saling menunggu.
2. **UPDATE bersyarat menjadi penentu akhir.** Kondisi `WHERE` dievaluasi ulang setelah kunci didapat, sehingga pemenang tidak bergantung pada data yang dibaca sebelumnya.
3. **Hold dan insert order berada dalam satu transaksi.** Kalau insert order gagal, hold ikut batal.

## Algoritma hold kuota (zona berdiri)

```sql
UPDATE zones SET held_count = held_count + $2
 WHERE id = $1 AND type = 'STANDING' AND capacity - held_count - sold_count >= $2;
```

Satu UPDATE bersyarat sudah atomik. Constraint `CHECK (held_count + sold_count <= capacity)` menjadi lapisan pengaman terakhir kalau suatu saat ada kode yang salah.

## Lazy expiry (perbaikan temuan T4)

Status hold tersimpan di `seats.status` dan `orders.hold_expires_at`. Kalau HoldExpiryJob terlambat atau mati, kursi bisa tampak tertahan padahal waktunya sudah habis. Karena itu waktu hold diperiksa di dua tempat lain:

- Saat hold baru dibuat, kursi `HELD` yang `held_until <= now()` boleh diambil order lain.
- Saat peta kursi ditampilkan, `Seat.EffectiveStatus` menampilkan kursi itu sebagai tersedia.

Job tetap berjalan untuk merapikan data, yaitu mengubah order menjadi `EXPIRED` dan melepas kuota zona berdiri. Untuk zona berdiri, lazy expiry tidak berlaku karena kuota berupa angka agregat. Pelepasannya sepenuhnya bergantung pada job, dan interval job dibatasi maksimal 60 detik agar NFR-03 tetap terpenuhi.

Pelepasan hold hanya menyentuh kursi yang masih dipegang order itu sendiri (`WHERE held_by_order = $1 AND status = 'HELD'`). Kursi yang sudah diambil order lain lewat lazy expiry tidak ikut terlepas.

## Konfirmasi saat lunas

`SeatInventory.Confirm` menghitung kursi yang masih dipegang order dengan kunci baris (`CountHeldBy`) **sebelum** mengubah apa pun. Bila jumlahnya kurang dari jumlah kursi order, tidak ada kursi yang diubah menjadi `SOLD`, dan `OrderService` menandai order `NEEDS_REFUND`. Langkah ini mencegah sebagian kursi terlanjur terjual sementara sisanya sudah milik orang lain.

## Permintaan pesanan yang terkirim dua kali (Idempotency-Key)

Konkurensi tidak hanya datang dari pembeli yang berbeda. Pembeli yang sama bisa mengirim `POST /api/orders` dua kali, misalnya karena klik ganda, koneksi ponsel yang putus setelah server sudah menahan kursi, atau browser yang mengulang permintaan. Tanpa pengaman, permintaan kedua membuat order baru dan menahan kuota sekali lagi, sehingga stok zona berdiri berkurang dua kali untuk satu pembeli.

Frontend membuat kunci acak per pilihan kursi atau jumlah tiket dan mengirimnya di header `Idempotency-Key`. Kunci yang sama dipakai lagi selama pilihan tidak berubah. Di server, `CreateOrderIdempotent` bekerja sebagai berikut:

1. Bila kunci sudah tercatat untuk pembeli itu dengan isi pesanan yang sama (hash dari zona, ID kursi yang diurutkan, dan jumlah), order lama dikembalikan dengan status 200 dan header `Idempotent-Replayed: true`, tanpa menyentuh inventori.
2. Bila belum, kunci diklaim dengan `INSERT ... ON CONFLICT DO NOTHING` di dalam transaksi hold, **sebelum** kursi atau kuota ditahan. Permintaan kembar yang datang bersamaan tertahan oleh baris yang belum commit, lalu mendapati klaimnya gagal dan membaca order milik permintaan pertama.
3. Bila hold gagal (kursi sudah diambil orang lain), transaksi dibatalkan dan klaim ikut hilang, sehingga kunci boleh dicoba lagi.
4. Kunci yang sama dengan isi pesanan berbeda ditolak dengan `422 IDEMPOTENCY_KEY_REUSED`, karena hampir pasti itu bug di klien.

Kunci dicatat per pembeli, jadi pembeli lain yang kebetulan memakai kunci yang sama tetap membuat order sendiri. Membatalkan order yang sudah dibatalkan kini juga dijawab berhasil (204) tanpa perubahan, sehingga tombol Batalkan yang terkirim dua kali tidak menampilkan error. Perilaku ini diuji di `TestCreateOrderIdempotent_ReplayDoesNotHoldTwice`, `TestCreateOrderIdempotent_KeyRules`, `TestCancelIsIdempotent`, dan test integrasi `TestOrderIdempotencyKeyUnderConcurrency` (lima permintaan paralel dengan kunci sama menghasilkan satu order dan satu hold).

## Hasil uji di PostgreSQL 16

SQL di atas diuji langsung ke PostgreSQL 16 dengan permintaan paralel, memakai pernyataan yang sama dengan repository.

| Skenario | Hasil |
| --- | --- |
| 200 transaksi bersamaan memperebutkan kursi A1 dan A2. Separuh mengirim urutan [A1, A2], separuh [A2, A1] | Tepat 1 berhasil, 199 ditolak, 0 deadlock. Kedua kursi dipegang order yang sama. |
| 200 permintaan bersamaan pada zona berdiri berkapasitas 50 | Tepat 50 berhasil, `held_count` = 50 |
| Hold lama lewat waktu, lalu kursi A1 diambil order baru | A1 berpindah ke order baru. `CountHeldBy` order lama = 1, sehingga `MarkPaid` order lama menghasilkan `NEEDS_REFUND`. |
| Rilis hold order lama | Hanya A2 yang dilepas, A1 tetap milik order baru |
| Memaksa kursi `HELD` tanpa pemilik, atau kuota melebihi kapasitas | Ditolak oleh constraint database |

Uji ini memeriksa SQL dan constraint. Uji beban lewat HTTP untuk NFR-02 (p95 ≤ 2 detik dengan 500 pengguna bersamaan) tetap perlu dijalankan dengan k6 atau JMeter setelah aplikasi berjalan (lihat 06-operasional.md).

## Hal yang perlu dijaga saat mengubah kode

- Jangan mengubah urutan `ORDER BY id` pada penguncian kursi.
- Jangan memanggil sistem eksternal (gateway, email) di dalam `WithinTx`.
- Setiap perubahan status order harus diawali `GetForUpdate` dan memeriksa status lama, supaya operasinya idempoten.
- Waktu `held_until` diisi dari jam aplikasi, sedangkan pembandingnya memakai `now()` milik database. Pastikan server aplikasi dan database disinkronkan dengan NTP.
