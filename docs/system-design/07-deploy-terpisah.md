# 07. Deploy Frontend dan Backend Terpisah

Status: **rancangan, belum diimplementasikan.** Dokumen ini menjelaskan apa yang berubah bila frontend (hasil build Vite) dan backend (binary Go) di-deploy di layanan yang berbeda, lalu memilih satu pola dan merinci perubahan kodenya.

## Kondisi sekarang

Rancangan saat ini mengandaikan frontend dan backend berada di satu origin. Hal itu terlihat dari beberapa tempat berikut.

| Area | Kode | Andaian same-origin |
| --- | --- | --- |
| Pemanggilan API | `frontend/src/api/client.ts` | `fetch("/api/...")` dengan path relatif dan `credentials: "same-origin"` |
| Development | `frontend/vite.config.ts` | Vite meneruskan `/api` ke `localhost:8080`, sehingga browser hanya melihat satu origin |
| Cookie session | `httpapi/handlers.go`, `middleware.go` | `__Host-ztix_session`, `HttpOnly`, `SameSite=Lax`, tanpa atribut `Domain` |
| CSRF | `httpapi/middleware.go` | Synchronizer token: token dikirim di body `GET /api/auth/session`, lalu dikembalikan lewat header `X-CSRF-Token` |
| CSP | `httpapi/middleware.go` | `connect-src 'self'`, dipasang backend pada halaman SPA yang ia sajikan sendiri |
| Login Google | `httpapi/google_oauth.go` | Hasil gagal diarahkan ke `/auth?...`, hasil sukses ke path internal (`safeOAuthReturn`) |
| Kembali dari e-wallet | `payment/service.go:75` | `ReturnURL = PUBLIC_BASE_URL + "/orders/{id}"` |
| Penyajian SPA | `internal/webui`, `api.go:156` | Backend meng-embed `frontend/dist` dan menyajikannya di `/` |

Bila frontend dipindah ke origin lain tanpa perubahan apa pun, semua path relatif di atas akan menunjuk ke host yang salah, cookie tidak ikut terkirim, dan browser menolak respons karena tidak ada header CORS.

## Pilihan pola

Ada tiga cara menaruh frontend dan backend di tempat berbeda. Yang menentukan adalah apakah browser menganggap keduanya *same-origin*, *same-site*, atau *cross-site*.

### A. Proxy `/api` di host frontend (direkomendasikan)

Host frontend (misalnya Vercel, Netlify, Cloudflare Pages, atau Nginx) meneruskan `https://ztix.id/api/*` ke backend. Bagi browser, semuanya tetap satu origin, sama seperti saat development dengan proxy Vite.

- Cookie, CSRF, dan CSP tidak berubah, dan CORS tidak dibutuhkan sama sekali.
- `PUBLIC_BASE_URL` diisi URL frontend, sehingga callback Google dan `ReturnURL` Xendit otomatis benar.
- Kekurangannya ada satu hop tambahan, dan header IP klien harus diatur ulang (lihat bagian rate limit).

### B. Subdomain dalam satu domain, dengan CORS

Frontend di `https://ztix.id` atau `https://app.ztix.id`, backend di `https://api.ztix.id`. Keduanya berbeda origin tetapi *same-site* karena domain terdaftarnya sama (`ztix.id`).

- Cookie `SameSite=Lax` tetap terkirim pada `fetch` antar-subdomain, karena Lax hanya menahan cookie pada request cross-site.
- Backend wajib menjawab CORS dengan credentials untuk origin frontend.
- Backend wajib tahu URL frontend agar redirect Google dan `ReturnURL` mengarah ke sana.

### C. Dua domain berbeda (ditolak)

Contohnya frontend di `ztix.vercel.app` dan backend di `ztix-api.onrender.com`. Domain `vercel.app` dan `onrender.com` terdaftar di Public Suffix List, sehingga kedua host itu **cross-site** walaupun sama-sama memakai subdomain. Cookie session lalu harus `SameSite=None`, dan cookie seperti ini dianggap cookie pihak ketiga yang diblokir Safari serta dibatasi Chrome. Akibatnya login gagal di sebagian browser. Selain itu `SameSite=None` membuka kembali risiko CSRF yang saat ini ditutup berlapis oleh Lax. Pola ini tidak dipakai. Bila domain sendiri belum ada, pakai pola A di domain bawaan host frontend.

### Keputusan

Pakai **A** bila host frontend mendukung rewrite ke URL luar, karena tidak ada aturan keamanan yang perlu dilonggarkan. Pakai **B** bila tidak. Kode disiapkan agar keduanya bisa dipilih lewat konfigurasi, dengan perilaku bawaan tetap same-origin.

## Perubahan untuk pola A

### Host frontend

Contoh untuk Vercel (`vercel.json`). Platform lain punya padanannya, misalnya `_redirects` di Netlify atau `location /api/` di Nginx.

```json
{
  "rewrites": [
    { "source": "/api/:path*", "destination": "https://api.ztix.id/api/:path*" },
    { "source": "/((?!api/).*)", "destination": "/index.html" }
  ],
  "headers": [
    {
      "source": "/(.*)",
      "headers": [
        { "key": "Content-Security-Policy", "value": "default-src 'self'; script-src 'self'; style-src 'self'; img-src 'self' data: https://api.xendit.co; connect-src 'self'; object-src 'none'; base-uri 'self'; form-action 'self'; frame-ancestors 'none'" },
        { "key": "X-Content-Type-Options", "value": "nosniff" },
        { "key": "Referrer-Policy", "value": "strict-origin-when-cross-origin" },
        { "key": "Permissions-Policy", "value": "camera=(self), microphone=(), geolocation=()" },
        { "key": "Cross-Origin-Opener-Policy", "value": "same-origin" },
        { "key": "Strict-Transport-Security", "value": "max-age=31536000; includeSubDomains" }
      ]
    }
  ]
}
```

Header keamanan wajib disalin ke host frontend karena halaman SPA tidak lagi disajikan backend. Nilainya harus sama persis dengan `securityHeaders` di `middleware.go`. Bila salah satunya diubah, yang lain ikut diubah.

### Backend

- `PUBLIC_BASE_URL` diisi URL frontend (`https://ztix.id`), bukan URL backend.
- Redirect URI di Google Cloud Console diisi `https://ztix.id/api/auth/google/callback`. Cookie state OAuth lalu dibuat dan dibaca di origin yang sama.
- URL webhook di Dashboard Xendit boleh langsung ke backend (`https://api.ztix.id/api/webhooks/payment`), karena webhook tidak memakai cookie.
- Tidak ada perubahan kode selain rate limit di bawah.

### Rate limit dan IP klien

Dengan pola A, request melewati dua proxy: edge host frontend, lalu proxy di depan backend. `clientIP` saat ini mengambil entri **paling kanan** dari `TRUSTED_PROXY_HEADER`, dan entri itu nanti berisi IP edge host frontend, bukan IP pembeli. Akibatnya semua pembeli berbagi satu bucket rate limit, sehingga satu orang yang spam bisa memblokir semua pembeli lain.

Perubahan yang dirancang:

- Tambah `TRUSTED_PROXY_HOPS` (bawaan `1`). `clientIP` mengambil entri ke-*n* dari kanan, dan *n* sama dengan jumlah proxy tepercaya.
- Bila platform menyediakan header IP klien yang tidak bisa dipalsukan (misalnya header khusus dari edge), header itu dipakai lewat `TRUSTED_PROXY_HEADER` dengan `TRUSTED_PROXY_HOPS=1`.
- Nilai yang benar **harus diverifikasi di platform yang dipakai** dengan cara mencatat header tersebut sekali di staging. Jangan menebak, karena salah hitung hop membuat IP bisa dikarang klien.

## Perubahan untuk pola B

### Konfigurasi backend

| Variabel | Contoh | Fungsi |
| --- | --- | --- |
| `FRONTEND_URL` | `https://ztix.id` | Tujuan redirect setelah login Google dan `ReturnURL` Xendit. Kosong berarti sama dengan `PUBLIC_BASE_URL` (perilaku sekarang) |
| `CORS_ALLOWED_ORIGINS` | `https://ztix.id` | Daftar origin yang boleh memanggil API dengan cookie, dipisah koma. Kosong berarti CORS mati (perilaku sekarang) |
| `SERVE_WEB` | `false` | Backend berhenti menyajikan SPA hasil embed. Bawaan `true` |

Validasi di `config.Load`:

- Setiap origin di `CORS_ALLOWED_ORIGINS` harus berupa `scheme://host[:port]` tanpa path, tanpa `*`, dan tanpa garis miring di akhir.
- Di production, setiap origin dan `FRONTEND_URL` wajib `https`.
- Di production, setiap origin wajib *same-site* dengan host `PUBLIC_BASE_URL`, artinya punya domain terdaftar yang sama. Origin yang cross-site ditolak saat start dengan pesan yang menjelaskan alasannya, agar pola C tidak terpakai tanpa sengaja.
- Wildcard `*` tidak pernah diterima, karena `Access-Control-Allow-Credentials: true` bersama `*` tidak sah dan memantulkan origin apa pun sama dengan mematikan same-origin policy.

### Middleware CORS (`httpapi/cors.go`)

Middleware baru dipasang di `chain` sebelum `loadSession`, dan hanya berlaku untuk path `/api/`.

- Bila header `Origin` ada dan **persis sama** dengan salah satu entri allowlist, backend mengirim:
  - `Access-Control-Allow-Origin: <origin itu>`
  - `Access-Control-Allow-Credentials: true`
  - `Access-Control-Expose-Headers: X-Request-ID, Retry-After`
- Header `Vary: Origin` **selalu** dikirim pada path `/api/`, agar cache perantara tidak menyajikan respons untuk origin yang salah.
- Preflight (`OPTIONS` dengan `Access-Control-Request-Method`) dari origin yang diizinkan dijawab `204` dengan:
  - `Access-Control-Allow-Methods: GET, POST, PUT, PATCH, DELETE`
  - `Access-Control-Allow-Headers: Content-Type, X-CSRF-Token`
  - `Access-Control-Max-Age: 600`
- Preflight dari origin lain dijawab `403` tanpa header CORS.
- `/api/webhooks/payment` tidak pernah diberi header CORS, karena hanya dipanggil server Xendit.

### Pemeriksaan Origin sebagai lapisan CSRF tambahan

Begitu CORS dibuka, pertahanan CSRF tidak boleh hanya bergantung pada SameSite. Middleware `csrf` ditambah satu aturan: request yang mengubah data (POST, PUT, PATCH, DELETE) ke `/api/`, kecuali webhook, ditolak `403 CSRF` bila header `Origin` ada tetapi bukan origin backend sendiri dan tidak ada di allowlist. Synchronizer token dan syarat `Content-Type: application/json` tetap berlaku seperti sekarang.

### Cookie

- Cookie session tetap `__Host-ztix_session`, `HttpOnly`, `Secure`, dan `SameSite=Lax`. Cookie tetap host-only di domain API dan **tidak** diberi atribut `Domain=.ztix.id`, agar subdomain lain tidak bisa membacanya atau menimpanya.
- Cookie state OAuth Google tetap di `Path=/api/auth/google` milik host API. Alurnya berupa navigasi penuh (frontend → API → Google → API), sehingga Lax tetap cukup.

### Redirect login Google

- `googleResultURL` dan redirect sukses diawali `FRONTEND_URL`. Contohnya `https://ztix.id/auth?o=login&error=google_failed`, dan setelah sukses `https://ztix.id` + `safeOAuthReturn(next)`.
- `safeOAuthReturn` tetap hanya menerima path internal, lalu path itu disambung ke `FRONTEND_URL` yang berasal dari konfigurasi. Dengan begitu tidak terjadi open redirect walaupun tujuannya kini URL absolut.
- Tombol "Masuk dengan Google" di `OtherPages.tsx:59` memakai `apiUrl("/api/auth/google/start?...")` agar navigasinya ke host API.

### `ReturnURL` Xendit

`payment.NewService` menerima `FRONTEND_URL`, bukan `PUBLIC_BASE_URL`, sehingga pembeli yang selesai di aplikasi ShopeePay kembali ke halaman order di frontend.

### Frontend

- Variabel baru di `.env` root: `VITE_API_BASE_URL`, misalnya `https://api.ztix.id`. Nilai ini tidak rahasia. Kosong berarti same-origin, yang dipakai pola A dan development.
- `api/client.ts` mendapat helper `apiUrl(path)` yang menyambung `VITE_API_BASE_URL` dengan path. `credentials` menjadi `"include"` bila base URL diisi, dan tetap `"same-origin"` bila kosong.
- Token CSRF tetap disimpan di memori. Respons `GET /api/auth/session` bisa dibaca lintas origin karena origin frontend ada di allowlist.
- CSP di host frontend: `connect-src 'self' https://api.ztix.id` dan `form-action 'self' https://api.ztix.id`. Selebihnya sama dengan contoh di pola A.

## Yang tidak berubah

- Semua aturan di `CLAUDE.md` tetap berlaku. Order hanya lunas lewat webhook yang lolos `x-callback-token`, dan key Xendit tetap dicek sesuai lingkungan.
- Tidak ada token di `localStorage` atau `sessionStorage`.
- Bawaan semua variabel baru mempertahankan perilaku same-origin, sehingga `make run` dan `make dev-web` tidak berubah.

## Test yang dirancang

| Test | Paket | Yang dicek |
| --- | --- | --- |
| `TestCORSAllowsListedOriginWithCredentials` | `httpapi` | Origin di allowlist mendapat `Allow-Origin` persis dan `Allow-Credentials: true` |
| `TestCORSIgnoresUnlistedOrigin` | `httpapi` | Origin lain tidak mendapat header CORS, dan preflight-nya `403` |
| `TestCORSNotOnWebhook` | `httpapi` | Webhook tidak pernah mendapat header CORS |
| `TestCORSVaryOrigin` | `httpapi` | `Vary: Origin` selalu ada di `/api/` |
| `TestUnsafeRequestRejectsForeignOrigin` | `httpapi` | POST dengan `Origin` asing ditolak `403` walaupun token CSRF benar |
| `TestGoogleRedirectUsesFrontendURL` | `httpapi` | Redirect gagal dan sukses mengarah ke `FRONTEND_URL` dan tidak bisa dibelokkan lewat `next` |
| `TestCORSOriginsValidated` | `config` | `*`, origin dengan path, `http` di production, dan origin cross-site ditolak |
| `TestCreatePaymentReturnURLUsesFrontend` | `payment` | `ReturnURL` memakai `FRONTEND_URL` |
| `TestClientIPHops` | `httpapi` | `TRUSTED_PROXY_HOPS=2` mengambil entri kedua dari kanan |

## Checklist sebelum deploy terpisah

- [ ] Pola dipilih (A atau B), dan domain frontend serta API berada di satu domain terdaftar.
- [ ] Header keamanan terpasang di host frontend dan sama dengan `securityHeaders`.
- [ ] Redirect URI di Google Cloud Console dan URL webhook di Dashboard Xendit sudah diganti.
- [ ] `PUBLIC_BASE_URL`, `FRONTEND_URL`, dan `CORS_ALLOWED_ORIGINS` terisi `https`.
- [ ] Header IP klien diverifikasi di staging, lalu `TRUSTED_PROXY_HEADER` dan `TRUSTED_PROXY_HOPS` diisi sesuai hasilnya.
- [ ] Login biasa, login Google, checkout, dan kembali dari ShopeePay dicoba di Chrome dan Safari.
