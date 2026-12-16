# 04. Pembayaran dan Webhook

ZTix bertindak sebagai merchant pada satu payment gateway, yaitu Xendit (AS-06). Integrasinya memakai Xendit Payments API v3 (`POST /v3/payment_requests`, header `api-version: 2024-11-11`) lewat `payment.XenditClient`, yang memenuhi interface `payment.GatewayClient`. `PaymentService` tidak tahu gateway mana yang dipakai, sehingga penyedia lain tetap bisa ditambahkan dengan membuat implementasi baru dari interface yang sama.

Tidak ada gateway palsu di kode produksi. Development memakai **mode test Xendit** dengan key `xnd_development_...`, sehingga alur yang diuji di laptop sama persis dengan alur di production. Test otomatis memakai server HTTP tiruan (`httptest`) di file `_test.go`, yang tidak ikut ter-build ke binary.

## Mode development dan production

| | Development (`APP_ENV` bukan `production`) | Production |
| --- | --- | --- |
| `XENDIT_SECRET_KEY` | Wajib berawalan `xnd_development_` | Wajib berawalan `xnd_production_` |
| Uang sungguhan | Tidak, semua transaksi berada di mode test | Ya |
| Cara melunasi pembayaran | Simulasi dari Dashboard Xendit mode test | Pembeli membayar sungguhan |
| `XENDIT_WEBHOOK_TOKEN` | Token webhook dari dashboard mode test | Token webhook dari dashboard mode live |

`config.Load` menolak start bila pasangan lingkungan dan key tertukar. Aturan ini mencegah dua kesalahan yang mahal: transaksi uang sungguhan saat development, dan production yang diam-diam memakai key test sehingga pembeli tidak pernah benar-benar ditagih. Saat start, log hanya mencatat `xendit_mode=test` atau `live`, tidak pernah isi key.

## Membuat transaksi (SEQ-15 s.d. SEQ-19)

1. Pembeli mengirim data pemesan dan metode bayar ke `POST /api/orders/{id}/checkout`.
2. `OrderService.Checkout` memeriksa bahwa hold masih aktif dan menyimpan data pemesan.
3. `PaymentService.CreatePayment` memeriksa batas nominal metode bayar, lalu memanggil gateway **di luar transaksi database** dengan batas bayar sama dengan sisa hold, dibulatkan ke bawah per menit (AS-05).
4. Instruksi bayar (nomor VA, QR string, atau tautan e-wallet) disimpan di tabel `payments` dan dikembalikan ke pembeli.

Payload per metode berikut sudah dicocokkan langsung dengan respons mode test Xendit pada Desember 2026.

| Metode ZTix | `channel_code` | `channel_properties` wajib | Instruksi yang dibaca dari `actions` | Batas nominal |
| --- | --- | --- | --- | --- |
| `QRIS` | `QRIS` | `expires_at` | `QR_STRING` | Rp1 s.d. Rp10.000.000 |
| `BCA_VA` | `BCA_VIRTUAL_ACCOUNT` | `display_name`, `expires_at` | `VIRTUAL_ACCOUNT_NUMBER` | Rp10.000 s.d. Rp50.000.000 |
| `BNI_VA` | `BNI_VIRTUAL_ACCOUNT` | `display_name`, `expires_at` | `VIRTUAL_ACCOUNT_NUMBER` | Rp1 s.d. Rp50.000.000 |
| `BRI_VA` | `BRI_VIRTUAL_ACCOUNT` | `display_name`, `expires_at` | `VIRTUAL_ACCOUNT_NUMBER` | Rp1 s.d. Rp50.000.000 |
| `MANDIRI_VA` | `MANDIRI_VIRTUAL_ACCOUNT` | `display_name`, `expires_at` | `VIRTUAL_ACCOUNT_NUMBER` | Rp1 s.d. Rp50.000.000 |
| `SHOPEEPAY` | `SHOPEEPAY` | `success_return_url`, `failure_return_url` | `WEB_URL` atau `DEEPLINK_URL`, ditambah `QR_STRING` | Rp1 s.d. Rp20.000.000 |

Beberapa catatan dari uji tersebut:

- VA tanpa `display_name` ditolak Xendit dengan `API_VALIDATION_ERROR`. Inilah penyebab VA selalu gagal dibuat pada versi sebelumnya, ditambah kode lama yang menolak semua metode selain QRIS sebelum request dikirim.
- `display_name` wajib cocok dengan pola `^(?! )[a-zA-Z0-9 .,']+$`, dan BCA membatasinya 50 karakter. ZTix mengisinya dengan nama pemesan yang sudah disaring ke karakter ASCII tersebut, maksimal 40 karakter. Huruf beraksen diganti spasi, dan nama yang kosong setelah disaring diganti "ZTix".
- `expires_at` dikirim dalam format RFC 3339 UTC tanpa pecahan detik. Versi sebelumnya tidak mengirim batas ini sama sekali, sehingga kode QRIS bisa hidup lebih lama dari hold.
- ShopeePay tidak menerima `expires_at` karena batas waktunya diatur Xendit. Bila pembeli membayar setelah hold habis, jalur pembayaran telat (T1) yang menangani.
- Tautan e-wallet hanya diterima bila berskema HTTPS. Frontend tetap memeriksa ulang host tujuan sebelum mengarahkan pembeli.

**Kartu kredit dan debit tidak didukung.** Payments API v3 meminta `card_details` berisi nomor kartu mentah dikirim dari server merchant. Itu membuat ZTix masuk cakupan PCI DSS, dan risikonya tidak sebanding untuk MVP. Bila nanti dibutuhkan, pakai halaman pembayaran yang di-host Xendit (Payment Link atau Payment Session) agar nomor kartu tidak pernah melewati server ZTix.

Checkout bersifat idempoten. Kalau pembeli menekan Bayar dua kali atau me-refresh halaman, sistem mengembalikan kode bayar yang sama dan tidak membuat charge baru. Index unik `payments_one_pending_idx` memastikan satu order hanya punya satu pembayaran `PENDING`. Pembeli yang ingin mengganti metode bayar harus membatalkan order lalu memesan ulang.

### Mencegah dua tagihan pada checkout bersamaan

Payments API v3 Xendit (`POST /v3/payment_requests`) tidak menyediakan header idempotensi. Header yang didokumentasikan hanya `api-version`, `for-user-id`, dan `with-split-rule`, sedangkan `reference_id` hanya wajib unik untuk kartu. Karena itu jaminan "satu order satu tagihan" harus dibuat di sisi ZTix. Versi sebelumnya memeriksa `PendingByOrder` lalu memanggil Xendit tanpa kunci, sehingga dua checkout yang datang hampir bersamaan (dua tab, atau klik ganda sebelum tombol nonaktif) bisa sama-sama membuat tagihan.

Sekarang `CreatePayment` bekerja dengan pola cadangan (reservation):

1. Lebih dulu memasukkan baris `payments` berstatus `PENDING` dengan `ready = false` memakai `INSERT ... ON CONFLICT (order_id) WHERE status = 'PENDING' DO NOTHING`. Index `payments_one_pending_idx` menjamin hanya satu permintaan yang berhasil.
2. Hanya pemenang cadangan yang memanggil Xendit, di luar transaksi database (aturan 3 di `CLAUDE.md`). Pemanggilan memakai `context.WithoutCancel` agar tagihan yang sudah dibuat tetap tercatat walaupun pembeli menutup halaman.
3. Bila Xendit berhasil, baris dilengkapi dengan `gateway_ref` dan instruksi, lalu `ready = true`. Bila gagal, cadangan dihapus sehingga pembeli bisa mencoba lagi.
4. Permintaan lain yang menemukan cadangan belum `ready` menerima `409 PAYMENT_IN_PROGRESS` dengan header `Retry-After: 2`. Frontend menunggu sebentar lalu mengulang, dan akhirnya menerima instruksi yang sama.
5. Cadangan yang tertinggal lebih dari satu menit, misalnya karena proses mati di tengah pemanggilan, boleh dihapus dan diambil alih. Batas ini jauh di atas timeout klien Xendit (15 detik).

Instruksi pembayaran, monitoring, dan pencocokan webhook hanya membaca baris dengan `ready = true`. Aturan ini diuji di `TestCreatePaymentInProgressDoesNotChargeTwice`, `TestCreatePaymentFailureReleasesReservation`, `TestCreatePaymentTakesOverStaleReservation`, dan test integrasi `TestConcurrentCheckoutSingleCharge` (delapan checkout paralel, satu panggilan gateway).

Sumber dokumentasi Xendit: [Create Payment Request](https://docs.xendit.co/apidocs/create-payment-request) dan [Migrasi Payment API v2 ke v3](https://docs.xendit.co/docs/migrate-payment-api-v2-to-v3).

Kalau Xendit menolak charge, pesan asli Xendit hanya dicatat di log server bersama kode order dan metode bayar. Pembeli menerima `502 PAYMENT_UNAVAILABLE` dengan pesan umum. Nama dan kontak pembeli tidak pernah ditulis ke log.

Pengamanan lain di `XenditClient`:

- Autentikasi HTTP Basic dengan secret key sebagai username, lewat HTTPS ke `https://api.xendit.co`.
- Klien HTTP tidak mengikuti redirect, sehingga header `Authorization` tidak mungkin terkirim ke host lain.
- Batas waktu 15 detik dan respons dibaca maksimal 1 MiB.
- Respons ditolak bila `reference_id` tidak sama dengan kode order yang diminta, atau bila status awalnya sudah `FAILED`, `CANCELED`, atau `EXPIRED`.

## Menerima notifikasi (SEQ-22 s.d. SEQ-35)

Endpoint `POST /api/webhooks/payment` tidak memakai session dan dikecualikan dari CSRF, karena pemanggilnya server Xendit. Sebagai gantinya, setiap notifikasi melewati pemeriksaan berikut secara berurutan.

| Langkah | Pemeriksaan | Bila gagal |
| --- | --- | --- |
| 1 | Body maksimal 64 KiB dan berupa JSON valid | 400, tidak dicatat |
| 2 | Notifikasi mentah dicatat ke `payment_notifications` beserta hasil verifikasi token | (selalu dicatat) |
| 3 | Header `x-callback-token` sama dengan `XENDIT_WEBHOOK_TOKEN`, dibandingkan dengan `subtle.ConstantTimeCompare`. Token kosong selalu ditolak | 403, log warning |
| 4 | Event dikenali (lihat tabel di bawah). Event lain dijawab 200 tanpa mengubah apa pun | |
| 5 | `data.reference_id` terisi dan dikenal di tabel `orders`, serta `data.currency` adalah IDR | 400 |
| 6 | Nominal yang di-capture (jumlah `captures[].capture_amount`, atau `request_amount` bila kosong) sama persis dengan `orders.total` | 400, log warning |
| 7 | Hasil diteruskan ke `OrderService` | 5xx bila database gagal, sehingga Xendit mengirim ulang |

| Event v3 | Syarat tambahan | Tindakan |
| --- | --- | --- |
| `payment.capture` | `data.status` = `SUCCEEDED` | `MarkPaid` |
| `payment_request.expiry`, `payment.expiry` | | `MarkFailed(EXPIRED)` |
| `payment.failure` | | `MarkFailed(FAILED)` |
| Event lain (`payment.authorization`, `refund.*`, dan seterusnya) | | Dicatat saja |

Aturan ini diuji di `TestClassify`, `TestHandleNotification`, dan `TestHandleNotificationRejectsOtherCurrency`.

## Idempotensi dan urutan notifikasi

Xendit bisa mengirim notifikasi yang sama lebih dari sekali, dan mengirim ulang notifikasi yang dijawab dengan status non-2xx dengan jeda yang makin panjang. ZTix menangani hal ini dengan aturan berikut.

- `MarkPaid` dan `MarkFailed` selalu mengunci baris order (`GetForUpdate`) lalu memeriksa status lama. Notifikasi lunas kedua untuk order yang sudah `PAID` tidak melakukan apa pun, sehingga tiket tidak terbit dua kali (AC-03, `TestMarkPaid_IdempotentAndIssuesTickets`).
- Notifikasi kedaluwarsa atau gagal untuk order yang sudah final diabaikan.
- Pengiriman email dan WhatsApp dilakukan setelah transaksi commit, sehingga notifikasi lambat tidak menahan kunci database.
- Respons webhook dibuat ringan. Pekerjaan berat seperti render PDF e-ticket sebaiknya dipindah ke antrean bila nanti ditambahkan.

## Pembayaran telat (E6, perbaikan temuan T1)

Notifikasi lunas bisa datang setelah order berstatus `EXPIRED` atau `FAILED`, misalnya karena pembeli membayar di detik terakhir lalu notifikasi tertunda, atau karena ShopeePay masih menerima pembayaran setelah hold habis. Uangnya sudah masuk, sehingga sistem tidak boleh mengabaikannya.

```mermaid
flowchart TD
  A[Lunas untuk order EXPIRED/FAILED] --> B{Hold ulang semua kursi/kuota berhasil?}
  B -- Ya --> C[Order PAID, tiket terbit]
  B -- Tidak --> D[Order NEEDS_REFUND, kursi tidak diubah]
  D --> E[Admin memproses refund manual, W-03]
```

Untuk order yang masih `AWAITING_PAYMENT`, sistem juga memeriksa apakah semua kursi masih dipegang order tersebut (`CountHeldBy`). Kalau ada kursi yang sudah diambil order lain lewat lazy expiry, order menjadi `NEEDS_REFUND` dan tidak ada kursi yang diubah menjadi `SOLD`. Kedua jalur diuji di `TestMarkPaid_LatePaymentSeatTaken` dan `TestMarkPaid_LatePaymentSeatStillFree`.

## Menguji pembayaran di development

1. Isi `XENDIT_SECRET_KEY` (mode test) dan `XENDIT_WEBHOOK_TOKEN` di `backend/.env`.
2. Webhook butuh URL publik. Jalankan tunnel HTTPS ke `localhost:8080` (misalnya ngrok atau Cloudflare Tunnel), lalu isi URL webhook pembayaran di Dashboard Xendit mode test dengan `https://<tunnel>/api/webhooks/payment`.
3. Buat order dan pilih metode bayar di aplikasi.
4. Lunasi lewat fitur simulasi pembayaran di Dashboard Xendit mode test. Xendit akan mengirim webhook `payment.capture` ke tunnel.
5. Halaman checkout berpindah sendiri ke layar berhasil dalam 5 detik.

Tidak ada endpoint simulasi di server ZTix. Satu-satunya jalan untuk membuat order lunas adalah webhook yang lolos verifikasi token.

## Yang wajib dilakukan sebelum produksi

- [x] Uji payload `XenditClient` di mode test untuk QRIS, BCA VA, BNI VA, BRI VA, Mandiri VA, dan ShopeePay.
- [ ] Uji ujung ke ujung di mode test, termasuk webhook lunas, kedaluwarsa, dan gagal untuk setiap metode.
- [ ] Uji ShopeePay di ponsel sungguhan, dan pastikan host tautan pembayaran di mode live lolos pemeriksaan host di `CheckoutPage`.
- [ ] Simpan `XENDIT_SECRET_KEY` dan `XENDIT_WEBHOOK_TOKEN` live di secret manager. Batasi izin API key hanya untuk Money-in.
- [ ] Atur URL webhook di Dashboard Xendit mode live ke `https://<domain>/api/webhooks/payment`.
- [ ] Tambahkan rekonsiliasi berkala dengan Get Payment Request API untuk order `AWAITING_PAYMENT` yang lewat batas waktu tanpa notifikasi.

## Referensi

- Xendit, *Create Payment Request* (Payments API v3): https://docs.xendit.co/apidocs/create-payment-request
- Xendit, *Payments API webhooks*: https://docs.xendit.co/docs/payments-api-webhooks
- Xendit, *Handling webhooks*: https://docs.xendit.co/docs/handling-webhooks
- Xendit, *Available payment methods*: https://docs.xendit.co/docs/available-payment-methods
