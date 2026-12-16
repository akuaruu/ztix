# PRD ZTix

Product Requirements Document untuk ZTix, platform penjualan tiket event dengan zona kursi bernomor dan zona berdiri.

| | |
| --- | --- |
| Status | Draft untuk rilis pertama (MVP) |
| Versi dokumen | 0.1 |
| Sumber kebutuhan | Laporan UTS RPL ST170 (nama lama proyek: TiketZona) |
| Dokumen terkait | `docs/PROJECT_CONTEXT.md`, `docs/system-design/`, `docs/api/`, `docs/database/` |

Semua ID kebutuhan (P, FR, NFR, AS, UC, AC, W, T) sama dengan ID di laporan UTS, sehingga PRD ini bisa ditelusuri balik ke analisis dan diagram UML. Bagian yang merupakan pendapat atau usulan tim, dan belum menjadi keputusan, ditandai dengan kata **usulan**.

## 1. Ringkasan produk

ZTix membantu penyelenggara event menjual tiket untuk dua jenis zona dalam satu event. Zona kursi memakai layout grid seperti bioskop dengan kelas Reguler dan VIP, sedangkan zona berdiri memakai kuota. Pembeli memilih kursi dari peta, lalu kursi itu ditahan selama 15 menit sampai pembayaran diterima, sehingga satu kursi tidak mungkin terjual ke dua orang. Setelah lunas, e-ticket ber-QR langsung terbit dan dipakai untuk check-in di pintu masuk.

Pembeda utamanya dibandingkan platform berbasis kategori seperti Eratix adalah pilihan kursi bernomor yang bisa disusun sendiri oleh penyelenggara, tanpa meninggalkan zona berdiri berbasis kuota.

## 2. Masalah yang diselesaikan

| Kode | Masalah | Dampak |
| --- | --- | --- |
| P1 | Kuota dan kursi tidak dikunci saat pembeli sedang bertransaksi | Satu kursi bisa dibeli dua orang, atau tiket terjual melebihi kapasitas |
| P2 | Tidak ada pilihan kursi bernomor pada platform berbasis kategori | Pembagian kursi dilakukan manual di lokasi dan menimbulkan antrean |
| P3 | Kursi atau kuota bisa tertahan tanpa batas waktu oleh pembeli yang tidak jadi membayar | Pembeli lain kehilangan kesempatan, tiket terlihat habis padahal belum terjual |
| P4 | Verifikasi pembayaran dan pengiriman tiket dilakukan manual | Panitia kewalahan saat penjualan ramai dan rawan salah kirim |
| P5 | Check-in memakai daftar nama | Proses masuk lambat dan sulit mendeteksi tiket yang dipakai dua kali |

Masalah ini berasal dari analisis dokumen (K1–K7) dan observasi Eratix (O1–O10) pada laporan UTS bagian 3.3.

## 3. Tujuan dan indikator keberhasilan

| Tujuan | Indikator | Target | Cara mengukur |
| --- | --- | --- | --- |
| Tidak ada kursi ganda | Kursi yang dimiliki lebih dari satu order aktif | 0 | Kueri pengecekan di `docs/system-design/06-operasional.md` (NFR-01) |
| Hold cepat saat war tiket | Latensi p95 `POST /api/orders` dengan 500 pengguna bersamaan | ≤ 2 detik | Uji beban k6 atau JMeter (NFR-02) |
| Kursi tidak tertahan sia-sia | Jeda dari hold habis sampai kursi tersedia lagi | ≤ 60 detik | Uji manual dan alert operasional (NFR-03) |
| Checkout singkat | Jumlah layar dari pilih zona sampai instruksi bayar | ≤ 5 | Uji usability minimal 5 pengguna (NFR-06) |
| Check-in cepat | Waktu dari scan sampai hasil tampil | ≤ 1 detik | 50 kali percobaan (NFR-07) |
| Platform bisa diandalkan | Ketersediaan bulanan selama periode penjualan | ≥ 99,5% | Pemantauan `/readyz` (NFR-05) |

Indikator bisnis berikut dipantau sejak rilis pertama, tetapi belum diberi target karena belum ada data pembanding:

- Rasio order yang berakhir lunas dibanding order yang dibuat.
- Rasio hold yang kedaluwarsa, sebagai bahan menyetel durasi hold bawaan.
- Jumlah order `NEEDS_REFUND` per event, yang seharusnya mendekati nol.
- Waktu rata-rata penyelenggara dari membuat event sampai event diajukan ke admin.

## 4. Pengguna

| Pengguna | Kebutuhan utama | Konteks pemakaian (asumsi tim) |
| --- | --- | --- |
| Pembeli | Mendapat kursi atau tiket yang diinginkan dengan cepat dan aman, e-ticket langsung terbit | Kebanyakan lewat ponsel, sering saat war tiket dengan koneksi tidak stabil |
| Penyelenggara | Tiket habis tanpa oversell, layout kursi bisa disusun sendiri, data penjualan jelas | Lewat laptop saat menyiapkan event, lewat ponsel saat memantau penjualan |
| Petugas check-in | Antrean masuk cepat dan tidak ada tiket ganda | Ponsel di pintu masuk, sering di tempat terang atau ramai |
| Admin platform | Platform bebas event palsu, order bermasalah tertangani | Laptop, beberapa kali sehari |
| Payment gateway | Data transaksi lengkap dan batas waktu bayar jelas | Sistem eksternal (Xendit) |
| Pengelola venue | Jumlah penonton tidak melebihi izin kapasitas | Tidak memakai aplikasi, kebutuhannya diwakili penyelenggara |

Konflik kepentingan yang memengaruhi desain, diambil dari stakeholder analysis laporan UTS:

- Pembeli ingin waktu hold lama, sedangkan pembeli lain dan penyelenggara ingin kursi cepat kembali. Keputusannya hold 15 menit, bisa diatur 10–30 menit.
- Penyelenggara ingin event langsung tayang, sedangkan admin ingin meninjau dulu. Keputusannya event wajib ditinjau, dan admin punya antrean review sendiri.
- Petugas ingin scan secepat mungkin, sedangkan validasi menambah waktu. Keputusannya validasi dilakukan dengan satu query atomik.

## 5. Ruang lingkup

### 5.1 MVP (rilis pertama)

Rilis pertama mencakup semua kebutuhan **Must Have** dan sebagian **Should Have** yang sudah ada kerangkanya di boilerplate.

| ID | Kebutuhan | Prioritas | Status di boilerplate |
| --- | --- | --- | --- |
| FR-01 | Registrasi dan login semua role | Must | Ada |
| FR-03 | Penyelenggara membuat event, jadwal, zona, harga, kuota, batas tiket, durasi hold | Must | Ada (halaman kerangka) |
| FR-04 | Layout zona kursi berbentuk grid dengan kelas Reguler, VIP, lorong, dan kursi diblokir | Must | Ada (editor kerangka) |
| FR-06 | Daftar dan detail event | Must | Ada |
| FR-07 | Pilih jenis zona, peta kursi dengan status terkini, atau jumlah tiket zona berdiri | Must | Ada |
| FR-08 | Hold semua kursi sekaligus dengan hitung mundur | Must | Ada |
| FR-09 | Penolakan hold bila kursi diambil orang lain, kuota kurang, atau melebihi batas | Must | Ada |
| FR-10 | Data pemesan, metode bayar, total, transaksi di payment gateway | Must | Ada, payload diuji di mode test Xendit |
| FR-11 | Notifikasi pembayaran terverifikasi mengubah order menjadi lunas | Must | Ada |
| FR-12 | Hold dilepas otomatis saat habis, gagal, atau dibatalkan | Must | Ada |
| FR-13 | E-ticket ber-QR terbit dan terkirim lewat email dan WhatsApp | Must | Ada, email lewat SMTP dan WhatsApp lewat Cloud API (keduanya aktif bila dikonfigurasi) |
| FR-14 | Check-in dengan validasi QR | Must | Ada, kamera di Android dan iPhone (BarcodeDetector bila tersedia, selain itu jsQR di Web Worker) dan input manual |
| FR-02 | Verifikasi penyelenggara dan review event oleh admin | Should | Ada (halaman kerangka) |
| FR-05 | Template layout disimpan di akun penyelenggara | Should | Ada |
| FR-15 | Pantau penjualan per zona | Should | Ada (tabel sederhana) |
| FR-16 | Ekspor data pembeli dan laporan penjualan ke CSV | Could | Ada, dikerjakan lebih awal dari rencana |

### 5.2 Setelah MVP

| ID | Kebutuhan | Prioritas |
| --- | --- | --- |
| (T1) | Admin menandai refund selesai, status order `REFUNDED` | Ada, dikerjakan lebih awal dari rencana (migrasi 0008) |
| (FR-11) | Rekonsiliasi pembayaran dengan Get Status API Xendit | Usulan |

### 5.3 Tidak dikerjakan untuk saat ini

| Kode | Fitur | Alasan |
| --- | --- | --- |
| W-01 | Order campuran kursi dan berdiri | Membuat hold dan pembayaran lebih rumit, diganti AS-01 |
| W-02 | Editor denah bebas (tribun melengkung) | Grid sudah cukup untuk sebagian besar venue, diganti AS-02 |
| W-03 | Refund otomatis | Melibatkan aturan keuangan, refund diproses manual oleh admin |
| W-04 | Transfer atau jual ulang tiket | Butuh aturan anti-calo tambahan |
| W-05 | Antrean virtual saat war tiket | Dibutuhkan untuk event sangat besar |
| W-06 | Pembayaran tunai di gerai retail | Tidak cocok dengan batas bayar 10–30 menit |
| W-07 | Penukaran e-ticket menjadi gelang | Proses fisik di lokasi |
| W-08 | Formulir data pembeli yang bisa diatur | Data pemesan dibuat tetap agar checkout sederhana |
| W-09 | Paket bundling tiket | Butuh aturan harga tambahan |

Mode gelap (dark mode), aplikasi mobile native, dan multi-bahasa juga tidak masuk MVP.

## 6. Fitur dan user story

Kriteria penerimaan AC-01 sampai AC-05 berasal dari laporan UTS. AC-06 dan seterusnya adalah tambahan PRD ini untuk fitur penyelenggara dan admin.

### 6.1 Pembeli

**US-01 Memilih kursi.** Sebagai pembeli, saya ingin memilih kursi tertentu dari peta, agar saya tahu persis di mana saya duduk.

- Peta menampilkan panggung di atas, label baris di kiri, lorong sebagai sel kosong, dan nomor kursi di setiap kotak.
- Status kursi terlihat dari warna, pola, dan simbol sekaligus: tersedia, VIP, pilihanku, ditahan orang lain, terjual, tidak dijual.
- Jumlah kursi yang bisa dipilih dibatasi sesuai event. Saat batas tercapai, kursi lain nonaktif dan alasannya ditulis di bawah peta (AC-05).

**US-02 Menahan kursi.** Sebagai pembeli, saya ingin kursi pilihan saya ditahan saat saya menekan Pesan, agar tidak diambil orang lain selama saya membayar.

- AC-01: bila dua pembeli memesan kursi yang sama hampir bersamaan, hanya satu yang berhasil. Pembeli lain melihat pesan bahwa kursi sudah diambil, dan petanya diperbarui.
- Semua kursi dalam satu pesanan ditahan sekaligus atau tidak sama sekali.
- Hitung mundur tampil di halaman checkout dan memakai waktu server.

**US-03 Membayar.** Sebagai pembeli, saya ingin membayar lewat VA atau QRIS, agar tidak perlu mengirim bukti transfer.

- Metode bayar: QRIS, BCA VA, BNI VA, BRI VA, Mandiri VA, dan ShopeePay. Kartu kredit tidak didukung di MVP agar nomor kartu tidak melewati server ZTix (PCI DSS).
- Ringkasan harga memisahkan harga tiket, biaya layanan, dan total.
- Kode bayar kedaluwarsa paling lambat saat hold habis (AS-05).
- AC-02: bila 15 menit berlalu tanpa pembayaran, order menjadi Kedaluwarsa dan kursi kembali tersedia paling lambat 60 detik kemudian.

**US-04 Menerima e-ticket.** Sebagai pembeli, saya ingin e-ticket langsung terbit setelah membayar, agar saya tidak menunggu panitia.

- AC-03: notifikasi lunas yang valid mengubah order menjadi Lunas, menerbitkan satu QR berbeda untuk setiap tiket, dan mengirimnya ke email serta WhatsApp.
- Halaman Tiket Saya menampilkan QR, zona, nomor kursi, dan status pemakaian.

### 6.2 Penyelenggara

**US-05 Membuat event.** Sebagai penyelenggara terverifikasi, saya ingin membuat event dengan jadwal, periode penjualan, batas tiket per order, dan durasi hold.

- AC-06: durasi hold di luar 10–30 menit atau batas tiket di luar 1–10 ditolak dengan pesan yang menyebut rentang yang benar.
- Event baru berstatus Draft dan tidak tampil ke publik.

**US-06 Menyusun layout zona kursi.** Sebagai penyelenggara, saya ingin menyusun layout kursi dengan mengklik sel grid, agar layout sesuai denah venue saya.

- Editor punya kuas Reguler, VIP, Lorong, dan Diblokir, serta input jumlah baris dan kolom sampai 100 × 100.
- Ringkasan jumlah kursi per kelas tampil di bawah grid.
- AC-07: setelah tiket pertama terjual, layout terkunci. Menambah zona kursi ditolak, sedangkan memblokir atau membuka kursi yang belum terjual tetap bisa (AS-08).

**US-07 Memakai template.** Sebagai penyelenggara, saya ingin menyimpan layout sebagai template dan memakainya lagi di event lain.

- AC-08: template yang dipakai disalin ke zona. Mengubah atau menghapus template setelahnya tidak mengubah zona event yang sudah ada (AS-03).

**US-08 Zona berdiri, petugas, dan pengajuan.** Sebagai penyelenggara, saya ingin menambah zona berdiri dengan kapasitas, menugaskan petugas check-in, lalu mengajukan event ke admin.

- Event tanpa zona tidak bisa diajukan.
- Event Partner bisa membuat akun petugas langsung dari halaman event, atau menugaskan akun petugas yang sudah ada lewat emailnya. Akun petugas hanya bisa membuka halaman pemindai tiket.
- Tiket yang sudah dipindai, termasuk pindaian yang ditolak, terpantau di halaman Check-in milik Event Partner.

**US-09 Memantau penjualan.** Sebagai penyelenggara, saya ingin melihat jumlah terjual, ditahan, kapasitas, dan pendapatan per zona.

### 6.3 Admin

**US-10 Verifikasi penyelenggara.** Sebagai admin, saya ingin melihat daftar penyelenggara yang belum diverifikasi dan memverifikasinya.

- AC-09: penyelenggara yang belum diverifikasi tidak bisa memakai fitur penyelenggara dan melihat pesan bahwa akunnya sedang ditinjau.
- Setiap verifikasi tercatat di audit log.

**US-11 Review event.** Sebagai admin, saya ingin menyetujui event atau mengembalikannya ke Draft.

- AC-10: hanya event berstatus Menunggu Review yang bisa diputuskan. Keputusan tercatat di audit log.

**US-12 Order perlu refund.** Sebagai admin, saya ingin melihat order yang sudah dibayar tetapi kursinya sudah diambil order lain, agar saya bisa memproses refund manual (T1, W-03).

- Daftar menampilkan kode order, event, zona, kontak pembeli, total, referensi gateway, dan waktu bayar.
- Setelah dana dikembalikan lewat dashboard Xendit, admin menandai order sudah direfund dengan nomor referensi refund. Order pindah ke tab Sudah Direfund, status order menjadi Sudah Direfund, dan aksinya tercatat di audit log. Penandaan kedua tidak mengubah referensi pertama.

### 6.4 Petugas check-in

**US-13 Validasi tiket.** Sebagai petugas, saya ingin memindai QR dan langsung tahu apakah tiket sah.

- Hasil memakai judul besar "Valid" atau "Ditolak" dengan warna latar status, ditambah zona dan nomor kursi.
- AC-04: QR yang sudah dipakai menampilkan Sudah Dipakai beserta waktu check-in sebelumnya, dan tidak mencatat check-in baru.
- Petugas hanya bisa memvalidasi tiket untuk event tempat dia ditugaskan.

## 7. Alur utama

### 7.1 Pembelian (maksimal 5 layar, NFR-06)

1. **Detail event**: pilih zona kursi atau zona berdiri.
2. **Pilih kursi atau jumlah**: peta kursi atau stepper jumlah, lalu tekan Pesan. Hold dimulai di sini.
3. **Checkout**: hitung mundur, ringkasan harga, data pemesan, metode bayar.
4. **Instruksi bayar**: nomor VA atau QRIS, halaman memeriksa status tiap 5 detik.
5. **Hasil**: berhasil dengan tautan ke Tiket Saya, atau gagal dengan alasan.

### 7.2 Penyelenggara

Daftar sebagai penyelenggara → menunggu verifikasi admin → buat event (Draft) → tambah zona kursi lewat editor grid atau template, dan zona berdiri → tugaskan petugas → ajukan ke admin → admin menyetujui → event tayang dan tiket bisa dibeli → pantau penjualan.

### 7.3 Status event

| Status | Arti | Siapa yang mengubah |
| --- | --- | --- |
| Draft | Sedang disiapkan, tidak tampil ke publik | Dibuat penyelenggara, atau dikembalikan admin |
| Menunggu Review | Diajukan dan menunggu keputusan admin | Penyelenggara |
| Tayang | Tampil ke publik, tiket bisa dibeli dalam periode penjualan | Admin |
| Selesai | Event sudah lewat, tidak tampil di katalog dan daftar event petugas | Otomatis oleh sistem setelah waktu mulai ditambah `EVENT_FINISH_AFTER` (bawaan 24 jam) |

## 8. Aturan bisnis

| Aturan | Nilai | Sumber |
| --- | --- | --- |
| Satu order hanya untuk satu zona | | AS-01 |
| Layout grid baris × kolom, sel R/V/./X, maksimal 100 × 100 | | AS-02 |
| Template disalin ke zona saat dipakai, sehingga perubahan template tidak memengaruhi event lama | | AS-03 |
| Durasi hold | Bawaan 15 menit, bisa diatur 10–30 menit, tidak bisa diperpanjang | AS-04 |
| Batas bayar di gateway | Sama dengan sisa hold, dibulatkan ke bawah per menit | AS-05 |
| Payment gateway | Satu merchant (Xendit), penarikan dana ke penyelenggara di luar sistem | AS-06 |
| Pembeli wajib login | | AS-07 |
| Layout terkunci setelah tiket pertama terjual | | AS-08 |
| Batas tiket per order | Bawaan 4, bisa diatur 1–10 | FR-03, FR-09 |
| Biaya layanan | Rp5.000 per tiket, ditanggung pembeli (dapat diubah lewat konfigurasi) | Usulan, lihat pertanyaan terbuka 1 |
| Kode order | `ZTX-YYYYMMDD-XXXXXX` | Desain |
| Pembayaran telat | Kursi ditahan ulang bila masih kosong, bila sudah diambil order lain maka order menjadi Perlu Refund | T1 |
| Refund | Manual oleh admin lewat dashboard gateway, lalu dicatat di ZTix dengan nomor referensi refund | W-03, T1 |

Rentang hold 10–30 menit dipilih dari perbandingan platform pada laporan UTS bagian 3.3. Moshtix memakai 10 menit, vivenu dan Hi.Events memakai bawaan 15 menit, Eventbrite memakai bawaan 20 menit, SimpleTix menyarankan tidak di bawah 8 menit, dan Brushfire memendekkan dari 30 menjadi 15 menit untuk event ramai.

## 9. Kebutuhan non-fungsional

| ID | Kebutuhan | Target |
| --- | --- | --- |
| NFR-01 | Konsistensi kursi dan kuota | 200 permintaan hold bersamaan untuk kursi yang sama menghasilkan tepat 1 berhasil |
| NFR-02 | Kinerja hold | p95 ≤ 2 detik dengan 500 pengguna bersamaan |
| NFR-03 | Pelepasan hold | Kursi tersedia lagi ≤ 60 detik setelah hold habis |
| NFR-04 | Keamanan | Signature notifikasi diverifikasi, token QR acak ≥ 128 bit, HTTPS |
| NFR-05 | Ketersediaan | ≥ 99,5% per bulan selama periode penjualan |
| NFR-06 | Usability | ≤ 5 layar sampai instruksi bayar, peta kursi bisa dipakai di layar 360 piksel |
| NFR-07 | Kinerja check-in | Validasi satu QR ≤ 1 detik |
| (tambahan) | Aksesibilitas | WCAG 2.2 level AA untuk alur pembeli dan check-in |
| (tambahan) | Privasi | Pengelolaan data pribadi mengikuti UU No. 27 Tahun 2022 tentang Pelindungan Data Pribadi |

## 10. Desain

Panduan teknis untuk developer ada di `.claude/skills/ztix-frontend-design/SKILL.md`, dan nilai token ada di `frontend/src/styles/tokens.css`. Bagian ini menjelaskan keputusan desainnya.

### 10.1 Prinsip

1. **Status selalu jelas.** Pembeli di tengah war tiket harus tahu kursi mana yang bisa dipilih, berapa sisa waktunya, dan apakah pembayarannya sudah masuk, tanpa menebak.
2. **Tenang dan fungsional.** Satu warna aksen, permukaan terang, tanpa gradien dekoratif. Perhatian pengguna disisakan untuk peta kursi dan hitung mundur.
3. **Ponsel dulu untuk pembeli dan petugas, laptop dulu untuk penyelenggara dan admin.**
4. **Tidak bergantung pada warna saja.** Setiap status punya pola atau simbol, sehingga tetap terbaca oleh pengguna buta warna dan di layar yang terkena sinar matahari.

### 10.2 Tipografi

Font utama ZTix adalah **Plus Jakarta Sans**.

| | |
| --- | --- |
| Perancang | Gumpita Rahayu, Tokotype |
| Asal | Dibuat untuk identitas program +Jakarta City of Collaboration tahun 2020 |
| Lisensi | SIL Open Font License 1.1, gratis untuk komersial |
| Bentuk | Geometric sans serif, variable font dengan sumbu ketebalan |
| Cara dipakai | Di-host sendiri lewat paket `@fontsource-variable/plus-jakarta-sans`, file latin sekitar 27 KB (woff2) |

Font ini dipilih karena beberapa alasan berikut.

- Dibuat oleh foundry Indonesia untuk identitas kota, sehingga cocok untuk produk lokal tanpa terlihat seperti template.
- Bukaan huruf (counter) yang lebar membuatnya tetap terbaca di ukuran kecil, termasuk nomor kursi di peta.
- Lisensi OFL membolehkan font di-host sendiri. Ini penting karena CSP ZTix hanya mengizinkan file dari origin sendiri, sehingga Google Fonts CDN tidak bisa dipakai.
- Satu file variable menggantikan beberapa file ketebalan.

Tim juga mempertimbangkan Inter, yang netral dan teruji tetapi sangat umum dipakai, serta font sistem saja, yang paling cepat tetapi tampilannya berbeda di Android, iOS, dan Windows. Keputusan ini termasuk **usulan** dan bisa diganti cukup dengan mengubah `--font-sans`.

Hitung mundur, nomor VA, dan kode order memakai **monospace sistem** (`ui-monospace`, SF Mono, Menlo). Lebar setiap digit sama, sehingga angka tidak bergeser saat berubah tiap detik dan nomor VA mudah dibaca per kelompok.

Skala ukuran huruf memakai basis 16 px.

| Token | Ukuran | Dipakai untuk |
| --- | --- | --- |
| `--fs-1` | 13 px | Label kecil, legenda, nomor kursi, keterangan tabel |
| `--fs-2` | 15 px | Teks isi, input, tombol |
| `--fs-3` | 17 px | Judul kartu event |
| `--fs-4` | 22 px | Judul bagian, nomor VA, logo |
| `--fs-5` | 30 px | Judul halaman, angka hitung mundur |

Ketebalan yang dipakai adalah 400 untuk teks isi, 600 untuk label dan tombol, 700 untuk judul, dan 800 untuk logo serta total harga. Tinggi baris teks isi 1,5.

### 10.3 Skema warna

ZTix memakai skema warna terang dengan satu aksen hijau tua kebiruan. Warna ini dipilih karena tidak berasosiasi dengan peringatan atau bahaya, dan terpisah jelas dari warna status merah dan oranye. Hijau untuk status berhasil (`--c-ok`) sengaja dibuat lebih kekuningan agar tidak tertukar dengan aksen. Kontras di bawah diukur dengan rumus WCAG.

| Token | Hex | Dipakai untuk | Kontras |
| --- | --- | --- | --- |
| `--c-bg` | `#f7f6f2` | Latar halaman (putih hangat) | |
| `--c-surface` | `#ffffff` | Kartu, tabel, form | |
| `--c-ink` | `#1b1d22` | Teks utama | 15,6:1 pada latar |
| `--c-ink-muted` | `#5c6270` | Teks pendukung, garis kursi | 5,7:1 pada latar |
| `--c-line` | `#d9d6cc` | Garis pemisah dekoratif | (tidak untuk teks atau batas elemen yang bisa diklik) |
| `--c-accent` | `#0f6e5f` | Tombol utama, tautan, kursi pilihanku, fokus | 6,2:1 dengan teks putih |
| `--c-accent-soft` | `#dcefe9` | Latar hitung mundur, kartu zona terpilih, info | 14,1:1 dengan teks utama |
| `--c-ok` / `--c-ok-soft` | `#1f7a3f` / `#e3f3e8` | Pembayaran berhasil, check-in valid, event tayang | 4,7:1 |
| `--c-warn` / `--c-warn-soft` | `#a35a00` / `#fdf0dd` | Sisa waktu kurang dari 2 menit, menunggu review | 4,7:1 |
| `--c-danger` / `--c-danger-soft` | `#b3261e` / `#fbe7e5` | Error, pembayaran gagal, check-in ditolak | 5,5:1 |
| `--c-seat-vip` | `#f3e7c4` | Isi kursi VIP | 13,7:1 dengan nomor kursi |
| `--c-seat-vip-line` | `#8a6d1c` | Garis kursi VIP | 4,9:1 pada putih |

Semua pasangan teks lolos batas 4,5:1 untuk teks normal. Warna `--c-line` hanya dipakai untuk garis dekoratif dan kursi yang tidak bisa diklik, karena kontrasnya 1,45:1.

### 10.4 Tampilan status kursi

| Status | Warna | Pola atau simbol | Bisa diklik pembeli |
| --- | --- | --- | --- |
| Tersedia Reguler | Putih, garis abu | Nomor kursi | Ya |
| Tersedia VIP | Krem, garis emas | Nomor kursi | Ya |
| Pilihanku | Hijau aksen | ✓ | Ya, untuk membatalkan pilihan |
| Ditahan orang lain | Arsir diagonal | Garis putus-putus | Tidak |
| Terjual | Abu tua | × | Tidak |
| Tidak dijual (diblokir) | Kosong | Garis titik-titik | Tidak |
| Lorong | Tidak digambar | | |

### 10.5 Tata letak dan komponen

- Jarak memakai kelipatan 4 px (`--sp-1` sampai `--sp-8`). Sudut kartu 10 px, sudut input 6 px.
- Target sentuh minimal 44 px untuk tombol dan 32 px untuk kursi. Peta yang lebih lebar dari layar di-scroll horizontal dan tidak diperkecil.
- Lebar konten maksimal 64 rem untuk halaman umum dan 34 rem untuk form dan checkout.
- Komponen utama: tombol (utama, biasa, tautan), kartu event, kartu zona, peta kursi, editor layout, hitung mundur, ringkasan harga, kartu instruksi bayar, kartu tiket dengan QR, hasil check-in, tabel, badge status, tab, kotak pesan (info dan error).
- Bar pesanan di halaman pilih kursi menempel di bawah layar, berisi jumlah kursi, subtotal, dan tombol Pesan.

### 10.6 Bahasa antarmuka

- Bahasa Indonesia yang datar dan jelas, dengan sapaan "kamu".
- Istilah teknis tidak muncul di layar pembeli. "Hold" ditulis "ditahan", "settlement" ditulis "pembayaran diterima".
- Pesan error menyebut apa yang terjadi dan apa yang bisa dilakukan. Contoh: "Sebagian kursi baru saja diambil pembeli lain. Peta sudah diperbarui, silakan pilih ulang."
- Label status order: Menunggu Pembayaran, Lunas, Kedaluwarsa, Gagal, Dibatalkan, Perlu Refund. Label status event: Draft, Menunggu Review, Tayang, Selesai.

### 10.7 Aksesibilitas dan gerak

- Target WCAG 2.2 AA. Semua elemen interaktif bisa dipakai dengan keyboard dan punya fokus yang terlihat.
- Peta kursi memakai tombol dengan `aria-pressed` dan label lengkap, misalnya "Kursi A5, VIP, tersedia, Rp350.000".
- Angka hitung mundur di layar berubah tiap detik, sedangkan pembaca layar hanya mengumumkannya sekali tiap menit. Hasil check-in diumumkan segera.
- Animasi hanya untuk perubahan status yang kecil, dan dimatikan bila pengguna memilih `prefers-reduced-motion`.

## 11. Struktur halaman

| Role | Path | Halaman |
| --- | --- | --- |
| Publik | `/` | Beranda |
| Publik | `/events` | Daftar event |
| Publik | `/events/:id` | Detail event, pilih zona dan kursi |
| Publik | `/auth` | Masuk dan daftar pembeli (email atau Google) |
| Publik | `/partner/login`, `/partner/register` | Masuk dan daftar Event Partner |
| Pembeli | `/orders/:id` | Checkout, instruksi bayar, hasil |
| Pembeli | `/transactions` | Riwayat transaksi dengan status real-time (menunggu pembayaran, lunas, kedaluwarsa, gagal) |
| Pembeli | `/tickets` | E-ticket ber-QR |
| Penyelenggara | `/organizer` | Daftar event milik sendiri |
| Penyelenggara | `/organizer/transactions` | Transaksi semua event, bisa disaring per event dan status |
| Penyelenggara | `/organizer/events/new` | Buat event |
| Penyelenggara | `/organizer/events/:id` | Ringkasan: zona dan penjualan, editor layout, zona berdiri, blokir kursi, ajukan review |
| Penyelenggara | `/organizer/events/:id/transactions` | Transaksi event ini |
| Penyelenggara | `/organizer/events/:id/staff` | Akun petugas check-in untuk event ini |
| Penyelenggara | `/organizer/events/:id/checkins` | Monitoring tiket yang sudah dipindai |
| Admin | `/admin`, `/admin/events`, `/admin/refunds` | Verifikasi penyelenggara, review event, order perlu refund |
| Petugas | `/checkin/login` | Masuk petugas, tanpa tautan daftar |
| Petugas | `/checkin` | Pemindai tiket (kamera atau input manual) |

Setelah login, pengguna diarahkan ke halaman utama role-nya: penyelenggara ke `/organizer`, admin ke `/admin`, petugas ke `/checkin`, dan pembeli ke halaman sebelumnya atau beranda. Area petugas tidak menampilkan navbar dan footer situs, karena akun petugas hanya dipakai untuk memindai tiket.

Daftar transaksi, akun petugas, dan monitoring check-in sudah tersambung ke backend. Daftar transaksi diperbarui dengan polling tiap 5 sampai 30 detik, dan monitoring check-in tiap 5 detik. Endpoint-nya dirangkum di `docs/api/README.md` bagian "Transaksi, petugas, dan monitoring check-in", dan tabel pendukungnya (`checkin_logs`) di `docs/database/schema.md`.

## 12. Integrasi pihak ketiga

| Sistem | Kegunaan | Status |
| --- | --- | --- |
| Xendit Payments API v3 | Payment request VA, QRIS, dan ShopeePay dengan batas bayar khusus, webhook `x-callback-token` | Payload diuji di mode test, webhook ujung ke ujung belum |
| Penyedia email (SMTP) | Kirim e-ticket | Ada lewat SMTP biasa, penyedianya bebas dan diatur di `SMTP_*` |
| WhatsApp Cloud API (Meta) | Kirim e-ticket lewat pesan template | Ada, aktif bila `WHATSAPP_*` diisi dan template disetujui Meta. Tanpa konfigurasi pesan hanya dicatat ke log |

Detail alur pembayaran, verifikasi signature, dan pembayaran telat ada di `docs/system-design/04-pembayaran.md`.

## 13. Keamanan dan privasi

Ringkasan dari `docs/system-design/05-standar-keamanan.md`:

- Password di-hash PBKDF2-HMAC-SHA256 600.000 iterasi, session di server dengan cookie HttpOnly, CSRF token, header keamanan ketat termasuk CSP.
- Notifikasi pembayaran diverifikasi signature dan nominalnya sebelum mengubah order.
- QR e-ticket berisi token acak 256 bit tanpa data pribadi.
- Data pribadi yang disimpan hanya nama, email, dan nomor WhatsApp pemesan. Penyelenggara hanya bisa melihat data pembeli event miliknya.

## 14. Rencana rilis

Tanggal belum ditetapkan, sehingga setiap rilis ditandai dengan syarat selesai.

| Rilis | Isi | Syarat selesai |
| --- | --- | --- |
| R0 Boilerplate (sekarang) | Alur pembeli lengkap dengan Xendit mode test, kerangka halaman penyelenggara dan admin, dokumentasi | `make test` lolos, `go.sum` dibuat, demo lokal berjalan |
| R1 MVP | Xendit sandbox, pengiriman email dan WhatsApp, pemindai kamera, rapikan halaman penyelenggara | Checklist produksi di `05-standar-keamanan.md` selesai, uji beban NFR-02 lulus, uji usability 5 pengguna |
| R2 | Rekonsiliasi pembayaran (ekspor CSV dan tandai refund selesai sudah masuk lebih awal) | Dipakai minimal satu event nyata |

## 15. Risiko

| Risiko | Dampak | Mitigasi |
| --- | --- | --- |
| Lonjakan pembeli saat war tiket melebihi kapasitas server | Hold lambat, pembeli kecewa | Uji beban sebelum event besar, antrean virtual di rilis berikutnya (W-05) |
| Bot memborong kursi dengan banyak akun | Tiket jatuh ke calo | Rate limit per pengguna, batas tiket per order, proteksi bot sebelum event besar |
| Notifikasi pembayaran terlambat | Pembeli sudah bayar tetapi hold habis | Batas bayar dibulatkan ke bawah, jalur pembayaran telat (T1), rekonsiliasi berkala |
| Penyelenggara salah menyusun layout | Kursi tidak sesuai venue | Pratinjau peta sebelum diajukan, review admin, blokir kursi tetap bisa setelah terkunci |
| Kebocoran data pembeli | Pelanggaran UU PDP | Akses data dibatasi per penyelenggara, log tanpa data pribadi, kebijakan retensi |
| Gateway berubah atau tidak tersedia | Pembayaran tidak bisa diproses | Gateway di belakang interface `GatewayClient`, sehingga penyedia lain bisa ditambahkan |

## 16. Pertanyaan terbuka

Keputusan berikut belum diambil dan perlu diputuskan tim sebelum R1.

1. **Biaya layanan.** Tetap Rp5.000 per tiket, persentase dari harga, atau berbeda per penyelenggara? Siapa yang menanggung biaya dari payment gateway?
2. **Kebijakan refund.** Selain kasus Perlu Refund, apakah pembeli boleh meminta refund bila event dibatalkan, dan dalam berapa hari?
3. **Verifikasi penyelenggara.** Dokumen apa yang wajib diperiksa admin (KTP, NPWP, akta organisasi), dan di mana disimpan?
4. **Event selesai.** Diputuskan otomatis: event menjadi Selesai setelah waktu mulai ditambah `EVENT_FINISH_AFTER` (bawaan 24 jam). Yang masih terbuka, apakah penyelenggara perlu bisa mengakhiri event lebih awal atau mengisi jam selesai sendiri.
5. **Penyedia notifikasi.** Email memakai SMTP dengan penyedia bebas, dan WhatsApp memakai WhatsApp Cloud API resmi Meta. Yang masih terbuka, siapa yang menanggung biaya pesan template WhatsApp per percakapan.
6. **Tiket atas nama.** Apakah nama pemegang tiket perlu dicetak di e-ticket dan dicek di pintu masuk sebagai langkah anti-calo?

## 17. Glosarium

| Istilah | Arti |
| --- | --- |
| Hold | Penahanan sementara kursi atau kuota untuk satu order sampai dibayar atau waktunya habis |
| Lazy expiry | Kursi yang waktu hold-nya sudah lewat dianggap tersedia saat dibaca, walaupun job pembersih belum berjalan |
| War tiket | Penjualan dengan banyak pembeli dalam detik-detik pertama |
| Zona kursi | Zona dengan kursi bernomor dari layout grid |
| Zona berdiri | Zona tanpa nomor kursi, dijual berdasarkan kuota |
| VA | Virtual Account, nomor rekening sementara untuk satu transaksi |
| QRIS | Standar kode QR pembayaran di Indonesia |
| Perlu Refund | Order yang sudah dibayar tetapi kursinya tidak bisa diberikan |
