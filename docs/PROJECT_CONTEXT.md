# Konteks Proyek ZTix

File ini merangkum seluruh konteks proyek dalam satu tempat: apa yang dibangun, kenapa bentuknya seperti ini, keputusan apa saja yang sudah diambil, dan di mana setiap bagian disimpan. File ini ditujukan untuk anggota tim baru, dosen yang membaca repo, dan asisten AI yang diminta membantu. Untuk aturan kerja harian di repo, lihat `CLAUDE.md`.

## 1. Apa itu ZTix

ZTix adalah platform penjualan tiket untuk event umum (konser, seminar, pertunjukan, olahraga, dan sejenisnya). Satu event bisa punya dua jenis zona:

- **Zona kursi**, berisi kursi bernomor yang disusun penyelenggara dalam grid seperti bioskop. Setiap kursi berkelas Reguler atau VIP dengan harga berbeda.
- **Zona berdiri**, dijual berdasarkan kuota tanpa nomor kursi.

Proses utamanya adalah pembelian tiket. Pembeli memilih kursi atau jumlah tiket, lalu sistem menahan (hold) pilihan itu selama 15 menit sambil menunggu pembayaran lewat VA atau QRIS. Setelah pembayaran diterima, e-ticket ber-QR terbit dan dipakai untuk check-in.

## 2. Asal proyek

ZTix berawal dari UTS kelompok mata kuliah Rekayasa Perangkat Lunak (ST170) di Universitas Amikom Yogyakarta. UTS itu meminta dokumen analisis dan desain dengan UML untuk satu studi kasus, terdiri dari enam soal: requirements engineering, use case, activity diagram, sequence diagram, class diagram, dan evaluasi keterlacakan.

Nama awal proyek adalah **TiketZona**, lalu diganti menjadi **ZTix**. Laporan UTS dan file diagram masih memakai nama lama, sedangkan seluruh kode dan dokumen di repo ini memakai nama ZTix.

## 3. Keputusan produk dan alasannya

| Keputusan | Alasan |
| --- | --- |
| Studi kasus platform tiket ala Eratix | Masalahnya nyata dan bisa dibandingkan langsung dengan platform yang sudah berjalan di Indonesia. Banyak event kecil masih menjual tiket lewat formulir daring dan transfer manual |
| Menambah kursi bernomor | Halaman layanan Eratix tidak mencantumkan fitur memilih kursi tertentu, sehingga event berkursi harus membagi kursi manual di lokasi |
| Event umum, tidak terbatas kampus | Agar layout dan aturan hold berlaku untuk venue apa pun |
| Zona hybrid (kursi dan berdiri dalam satu event) | Banyak event punya tribun duduk sekaligus area festival |
| Satu order hanya satu zona (AS-01) | Pembeli memilih salah satu jenis zona. Order campuran membuat hold dan pembayaran jauh lebih rumit (W-01) |
| Layout grid diisi penyelenggara (AS-02) | Mirip pemilihan kursi bioskop, cukup untuk sebagian besar venue tanpa editor denah bebas (W-02) |
| Layout per event, bisa disimpan sebagai template (AS-03) | Penyelenggara yang memakai venue yang sama tidak perlu menyusun ulang. Template disalin, sehingga mengubah template tidak merusak event yang sudah berjalan |
| Hold 15 menit, bisa diatur 10–30 menit (AS-04) | Diambil dari perbandingan durasi hold di Moshtix, vivenu, Hi.Events, Eventbrite, SimpleTix, dan Brushfire pada laporan bagian 3.3 |
| Batas bayar sama dengan sisa hold (AS-05) | Kode bayar tidak bisa dipakai setelah kursi dilepas |
| Fokus pada proses transaksi | Ruang lingkup UTS. Fitur lain tetap ditulis sebagai kebutuhan tetapi tidak dimodelkan sampai sequence diagram |

## 4. Cara kebutuhan dikumpulkan

Teknik elicitation pada laporan memakai sumber yang benar-benar diperiksa kelompok:

- Analisis dokumen (K1–K7) terhadap berita dan artikel tentang masalah tiket di Indonesia, yaitu server tumbang saat war tiket, pembayaran gagal, tiket terlihat habis padahal belum terjual, QR digandakan, kursi bernomor tidak sesuai venue, penipuan lewat transfer manual, dan penonton melebihi kapasitas.
- Observasi pembanding (O1–O10) terhadap halaman event Eratix, mulai dari kategori tiket, metode bayar, aturan masuk, sampai kebijakan refund dan platform fee. Durasi hold dibandingkan dari dokumentasi platform tiket luar negeri karena Eratix tidak mencantumkannya.

Wawancara dan kuesioner tidak dilakukan, sehingga laporan tidak mencantumkan hasil keduanya. Kalau nanti tim melakukan wawancara dengan penyelenggara event sungguhan, hasilnya bisa menggeser prioritas di PRD, terutama pertanyaan terbuka soal biaya layanan dan refund.

## 5. Artefak yang ada

| Artefak | Lokasi | Catatan |
| --- | --- | --- |
| Laporan UTS lengkap (Soal 1–6) | Claude Doc "Laporan UTS RPL — Sistem Pemesanan Tiket Event TiketZona" | Masih bernama TiketZona |
| Diagram UML yang bisa diedit | 5 file `.drawio` (use case, activity UC-07, sequence UC-07, domain class, design class) | Masih bernama TiketZona |
| PRD | `docs/PRD.md` | Fitur MVP, user story, desain (font, warna), rencana rilis |
| System design | `docs/system-design/` | Arsitektur, data, konkurensi, pembayaran, keamanan, operasional |
| API contract | `docs/api/openapi.yaml`, `docs/api/README.md` | Dicek otomatis terhadap route di kode |
| Skema database | `docs/database/schema.dbml`, `docs/database/schema.md` | DBML untuk dbdiagram.io dan Mermaid |
| Jejak kebutuhan | `docs/traceability.md` | FR/NFR ke kode, endpoint, halaman, dan test |
| Kode | `backend/`, `frontend/` | Monolith Go + React TypeScript |
| Skill untuk asisten AI | `.claude/skills/caveman`, `.claude/skills/ztix-frontend-design` | |

## 6. Arsitektur singkat

- **Satu binary Go** menyajikan API JSON dan file frontend hasil build (di-embed). Database satu PostgreSQL.
- **Backend hanya memakai standard library Go**, kecuali driver PostgreSQL `pgx` yang di-import di `cmd/ztix` saja.
- **Frontend** React 18, TypeScript, Vite, dengan font Plus Jakarta Sans yang di-host sendiri.
- **Konsistensi kursi** dijaga di database: kunci baris berurutan, UPDATE bersyarat, dan constraint. Hasil uji 200 transaksi paralel ada di `docs/system-design/03-hold-dan-konkurensi.md`.
- **Pembayaran** lewat interface `GatewayClient` dengan implementasi Xendit Payments API v3. Development memakai mode test Xendit, tanpa gateway palsu.

Peta paket backend ke class pada design class diagram ada di `docs/system-design/01-arsitektur.md`.

## 7. Perbedaan kode dengan rancangan UTS

Evaluasi pada Soal 6 menemukan lima kekurangan rancangan (T1–T5). Semuanya diperbaiki langsung di kode:

| Temuan | Perbaikan |
| --- | --- |
| T1 Pembayaran telat belum dimodelkan | Kursi ditahan ulang bila masih kosong, bila tidak order menjadi `NEEDS_REFUND` dan muncul di halaman admin |
| T2 Jalur zona berdiri belum punya sequence | `QuotaInventory` diimplementasikan dan diuji |
| T3 OrderService dan PaymentService saling memanggil | Dipisah lewat interface `OrderSettler` dan `PaymentStarter` |
| T4 Status hold tersimpan di dua tempat | Lazy expiry di peta kursi dan saat hold baru |
| T5 Tipe data antarkomponen belum digambar | Struct eksplisit di paket `domain` |

Perubahan lain dibanding diagram: penguncian layout (AS-08) dipicu saat order pertama lunas, karena mengunci di setiap hold akan membuat baris event menjadi rebutan saat war tiket.

## 8. Status implementasi

| Area | Status |
| --- | --- |
| Alur pembeli (pilih zona, kursi, hold, checkout, bayar, tiket) | Lengkap dengan Xendit mode test |
| Check-in petugas | Lengkap dengan input manual, pemindai kamera belum |
| Halaman penyelenggara | Kerangka: daftar event, buat event, editor layout grid, template, zona berdiri, blokir kursi, petugas, statistik |
| Halaman admin | Verifikasi penyelenggara, review event, daftar order perlu refund beserta penandaan refund selesai |
| Xendit | Payload enam metode bayar diterima mode test. Webhook ujung ke ujung belum diuji |
| Email dan WhatsApp | Email lewat SMTP bila `SMTP_*` diisi, WhatsApp lewat WhatsApp Cloud API bila `WHATSAPP_*` diisi. Tanpa konfigurasi keduanya hanya dicatat ke log |
| Status otomatis | Event tayang otomatis menjadi Selesai setelah waktu mulai ditambah `EVENT_FINISH_AFTER`. Admin menandai order Perlu Refund menjadi Sudah Direfund dengan nomor referensi Xendit |
| Ekspor CSV (FR-16) | Ada, data pembeli dan penjualan per zona, tercatat di audit log |

## 9. Hal yang belum terverifikasi

- Image Docker belum pernah di-build langsung. `backend/go.sum` sudah ada, dan `cmd/ztix` sudah dikompilasi bersama driver `pgx` dengan Go 1.24 (versi di Dockerfile), tetapi `docker build` sendiri belum dijalankan.
- Uji beban HTTP untuk NFR-02 dan uji usability untuk NFR-06 belum dilakukan.

## 10. Kode ID yang dipakai di seluruh dokumen

| Awalan | Arti | Contoh |
| --- | --- | --- |
| P | Masalah | P1 kursi tidak dikunci |
| K, O | Sumber elicitation (analisis dokumen, observasi) | K6, O3 |
| FR, NFR | Kebutuhan fungsional dan non-fungsional | FR-08 hold |
| AS | Asumsi atau keputusan desain | AS-04 durasi hold |
| W | Tidak dikerjakan untuk saat ini (Won't) | W-03 refund otomatis |
| UC | Use case | UC-07 Membeli Tiket |
| ACT | Langkah pada activity diagram | ACT-09 pilih ulang kursi |
| SEQ | Pesan pada sequence diagram | SEQ-25 markPaid |
| AC | Acceptance criteria | AC-01 rebutan kursi |
| T | Temuan evaluasi Soal 6 | T4 status hold ganda |
| US | User story di PRD | US-06 editor layout |
| E, A | Exception flow dan alternative flow pada spesifikasi UC-07 | E6 pembayaran telat |

## 11. Mulai dari mana

- Menjalankan aplikasi: `README.md`.
- Memahami produk: `docs/PRD.md`.
- Mengubah logika hold atau pembayaran: baca `docs/system-design/03` dan `04` dulu.
- Menambah endpoint: perbarui `docs/api/openapi.yaml`, lalu jalankan `make test`.
- Mengubah tabel: tambah file migrasi baru, lalu perbarui `docs/database/`.
