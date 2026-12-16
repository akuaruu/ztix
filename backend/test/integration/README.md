# Test Integrasi ZTix

Folder ini berisi test integrasi yang menjalankan aplikasi ZTix secara utuh terhadap PostgreSQL sungguhan. Handler HTTP, middleware (session, CSRF, rate limit), service, dan repository yang dipakai sama persis dengan produksi, karena test merangkainya lewat `app.Wire`. Hanya dua sistem eksternal yang diganti. Klien payment gateway diganti test double yang hanya membuat instruksi bayar, sehingga tidak ada panggilan ke Xendit. Bucket Supabase Storage diganti `memBucket` di memori, sehingga test tidak butuh access key dan tidak meninggalkan objek di bucket sungguhan. Order tetap hanya bisa lunas lewat `POST /api/webhooks/payment` dengan `x-callback-token` yang benar, sama seperti di produksi.

Unit test di `backend/internal/...` memakai test double di memori dan tidak bisa membuktikan hal yang bergantung pada database, misalnya kunci baris, UPDATE bersyarat, constraint, dan isi query SQL. Test di folder ini mengisi celah tersebut.

## Cara menjalankan

Dari root repo:

```
make test-integration
```

atau langsung:

```
cd backend/test/integration
go test -count=1 ./...
```

Secara bawaan test menjalankan PostgreSQL embedded (pustaka `fergusstrange/embedded-postgres`) di folder sementara dan port acak, lalu menghapusnya lagi setelah selesai. Docker tidak diperlukan. Saat pertama kali dijalankan, pustaka ini mengunduh binary PostgreSQL dari Maven Central dan menyimpannya di cache pengguna, sehingga run berikutnya bisa berjalan tanpa internet. Seluruh test selesai dalam kurang dari satu menit.

Untuk memakai server PostgreSQL yang sudah ada, isi `ZTIX_TEST_DATABASE_URL`:

```
ZTIX_TEST_DATABASE_URL=postgres://user:pass@localhost:5432/ztix_test go test -count=1 ./...
```

Test lalu membuat schema baru bernama `ztix_it_<acak>`, menjalankan migrasi di dalamnya, dan menghapus schema itu di akhir. Variabel ini sengaja berbeda dari `DATABASE_URL`, sehingga `backend/.env` tidak pernah terpakai tanpa sengaja. Walaupun test hanya menyentuh schema miliknya sendiri, jangan mengarahkan variabel ini ke database produksi.

## Mengapa modul Go terpisah

Folder ini punya `go.mod` sendiri (`module ztix/test/integration`, dengan `replace ztix => ../..`). Ada dua alasan:

- `embedded-postgres` hanya dibutuhkan test, jadi tidak boleh masuk ke `go.mod` aplikasi yang sengaja hanya bergantung pada pgx.
- `go test ./...` di `backend/` tetap berjalan tanpa database dan tanpa unduhan, sesuai janji di `CLAUDE.md`.

Aturan "hanya `cmd/ztix` yang boleh meng-import driver database" berlaku untuk kode aplikasi. Modul test ini meng-import driver pgx karena perannya sama dengan `cmd/ztix`, yaitu membuka koneksi lalu menyerahkannya ke `app.Wire`.

## Daftar test

| Test | Yang dibuktikan | ID laporan |
| --- | --- | --- |
| `TestMigrationsIdempotentUnderConcurrency` | Migrasi 0001 sampai 0007 berjalan, dan menjalankannya lagi dari empat goroutine serentak tidak mengulang file apa pun | NFR-05 |
| `TestConcurrentHoldSameSeatOnlyOneWins` | 20 pembeli memilih kursi yang sama serentak lewat HTTP, tepat satu mendapat 201 dan sisanya 409 `SEAT_UNAVAILABLE` | NFR-01, AC-01, FR-09 |
| `TestStandingQuotaNeverOversold` | 12 pembeli menyerbu zona berdiri berkapasitas 5, tepat 5 berhasil dan `held_count` tidak melebihi kapasitas | NFR-01, T2 |
| `TestConcurrentCheckInOnlyOnce` | QR yang sama dipindai dari 8 perangkat serentak, tepat satu `VALID`, sisanya `ALREADY_USED`, dan 8 pindaian tercatat di `checkin_logs` | AC-04, FR-14 |
| `TestPurchaseFlowPaidOnlyThroughWebhook` | Login HTTP (cookie HttpOnly dan CSRF), hold dua kursi dengan total dihitung server, checkout idempoten, webhook dengan token salah (403) dan nominal salah (400) tidak mengubah order, webhook sah dua kali tetap menerbitkan dua tiket saja | FR-08 sampai FR-11, FR-13, NFR-04 |
| `TestHoldExpiryReleasesSeat` | Hold yang lewat waktu dilepas `ExpireDue`, kursi bisa dibeli pembeli lain, dan pembayaran yang telat menjadi `NEEDS_REFUND` tanpa tiket | FR-12, AC-02, T1 |
| `TestOrderPaginationFilterAndIsolation` | Pagination tanpa duplikat antarhalaman, urutan menunggu bayar di atas, filter beberapa status, `counts`, pencarian kode dan email, ringkasan pendapatan, validasi parameter, serta isolasi data pembeli dan penyelenggara (404) | FR-10 sampai FR-12, FR-15 |
| `TestStaffAccountLifecycle` | Akun petugas dibuat Event Partner dengan role tetap `CHECKIN_STAFF`, email ganda 409, penyelenggara lain 404, pencabutan menghapus session petugas, dan audit log tercatat | US-08, FR-14 |
| `TestOrderIdempotencyKeyUnderConcurrency` | Lima `POST /api/orders` paralel dengan `Idempotency-Key` yang sama (zona berdiri lalu zona kursi) menghasilkan satu 201, empat 200 dengan `Idempotent-Replayed`, satu order, dan satu hold. Kunci yang sama untuk jumlah berbeda ditolak 422 tanpa hold baru | NFR-01, FR-08 |
| `TestConcurrentCheckoutSingleCharge` | Delapan checkout paralel untuk satu order dengan gateway lambat hanya memanggil gateway sekali; sisanya 200 atau 409 `PAYMENT_IN_PROGRESS` dengan `Retry-After`. Checkout ulang mengembalikan instruksi yang sama, dan pembatalan dua kali sama-sama 204 | FR-10, FR-12 |
| `TestBannerUploadServeAndVisibility` | SVG dan banner persegi ditolak, banner PNG masuk bucket dan muncul sebagai `imageUrl` bersama `minPrice`, mengganti banner menghapus objek lama, header cache publik untuk event tayang, banner draft hanya untuk pemiliknya, dan menghapus banner ikut menghapus objeknya | FR-06 |
| `TestLegacyBannerStillServedUntilReplaced` | Banner lama berbentuk bytea di `event_banners` tetap tersaji, lalu barisnya hilang setelah penyelenggara mengunggah ulang ke bucket | FR-06 |
| `TestVenueMapAndStagePosition` | Denah dengan sisi terpanjang kurang dari 1000 px ditolak, denah sah masuk bucket denah dan muncul sebagai `venueMapUrl`, zona kursi bawaan berposisi panggung `TOP`, posisi `RIGHT` tersimpan, posisi tak dikenal ditolak 400, dan hapus denah ikut menghapus objeknya | FR-04, FR-06 |
| `TestStageCellsAndVenueCapacity` | Event tanpa `venueCapacity` ditolak 400. Sel `S` tidak menjadi kursi dan tersimpan di `zones.stage_areas` sebagai dua persegi untuk panggung bentuk T. Zona berdiri yang membuat total melebihi kapasitas ditolak 400, yang tepat sama dengan kapasitas diterima, dan detail event memuat `venueCapacity`, `capacityUsed`, serta `stageAreas` | FR-03, FR-04 |
| `TestVenueCapacityUnderConcurrency` | Enam zona berdiri berkuota 3 ditambahkan serentak ke event berkapasitas 10, tepat tiga diterima karena baris event dikunci `FOR UPDATE` sebelum kapasitas dihitung | FR-03, NFR-01 |
| `TestExportCSV` | Pembeli melunasi dua kursi lewat webhook dengan nama pemesan `=SUM(1+1)`, lalu penyelenggara mengunduh `tickets.csv` dan `sales.csv`: file ber-BOM, nama diberi awalan `'`, nomor WhatsApp tidak ikut, total terjual 2, penyelenggara lain 404, pembeli 403, dan dua ekspor tercatat di `audit_logs` | FR-16, UC-15 |
| `TestRedisStore` | Adaptor Redis menulis kunci berawalan dan berversi dengan TTL, menghapus beberapa kunci, dan mengambil lalu menghapus himpunan session | NFR-05 |
| `TestRedisTokenBucket` | Skrip Lua token bucket menolak permintaan setelah burst habis, tidak memengaruhi IP atau limiter lain, kunci ber-TTL, dan IP tidak tersimpan apa adanya | Keamanan |
| `TestCacheInvalidatedAfterHold` | Peta kursi dan sisa kuota yang sudah di-cache langsung berubah setelah hold dan pembatalan, dan pembeli kedua tetap 409 | NFR-01 |
| `TestSessionCacheRevocation` | Session di cache langsung ditolak setelah logout dan pencabutan petugas, penyelenggara yang baru diverifikasi langsung bisa masuk, dan hash password tidak ikut di-cache | Keamanan |
| `TestRedisDownFailsOpen` | Redis dimatikan di tengah test, detail event, hold, peta kursi, dan session tetap dilayani dari database | NFR-05 |
| `TestRateLimitSharedAcrossInstances` | Dua instance memakai Redis yang sama, permintaan login ke-6 yang dibagi ke dua instance tetap 429 | Keamanan |
| `TestMarkRefundedFlow` | Order `NEEDS_REFUND` ditandai `REFUNDED` oleh admin dengan nomor referensi, pembeli 403, referensi kosong 400, order lain 404 atau 409, penandaan kedua tidak menimpa referensi, satu audit log, dan webhook lunas ulang tidak menghidupkan order | T1, W-03, UC-16 |
| `TestEventFinishDue` | Event yang mulai lebih dari 24 jam lalu menjadi `FINISHED`, langsung 404 untuk publik walau sempat di-cache, hilang dari daftar event petugas, tidak bisa dibeli, dan tercatat sekali di audit log; event yang mulai 23 jam lalu tidak tersentuh | FR-02, PRD pertanyaan terbuka 4 |

## Menulis test baru

- Panggil `newEnv(t)` di awal setiap test. Setiap env punya instance aplikasi sendiri dengan Redis tiruan (`miniredis`) sendiri, sehingga rate limiter dan cache tidak terbawa antartest. Untuk meniru dua instance di belakang load balancer, pakai `newEnvOn(t, mr)` dengan `mr` yang sama.
- Cache selalu aktif di test. Bila test mengubah data langsung lewat SQL lalu membaca endpoint publik yang sudah pernah dibaca, hapus dulu cache-nya atau ubah data lewat service (`e.events`), yang memakai cache yang sama dengan aplikasi.
- Data dibuat dengan ID dan email acak (`e.user`, `e.publishedEvent`), sehingga test tidak saling bergantung walau berbagi satu database. Karena itu, pemeriksaan jumlah baris harus selalu dibatasi pada event atau pengguna milik test tersebut.
- `e.session(u)` membuat session langsung di tabel `sessions` dengan format yang sama seperti `auth.Service`, agar test dengan banyak pembeli tidak menunggu PBKDF2 berulang kali. Jalur login HTTP tetap diuji di `TestPurchaseFlowPaidOnlyThroughWebhook`.
- Jangan memanggil `t.Fatal` di dalam goroutine. Helper `parallel` dan `client.do` sudah memakai `t.Errorf` untuk kegagalan di goroutine.
