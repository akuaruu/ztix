import { Link } from "react-router-dom";
import { SITE } from "../../lib/site";

export type InfoSlug = "tentang" | "syarat-ketentuan" | "kebijakan-privasi" | "pengembalian-dana";

interface InfoContent {
  eyebrow: string;
  title: string;
  lead: string;
  sections: { heading: string; paragraphs: string[] }[];
}

const CONTENT: Record<InfoSlug, InfoContent> = {
  tentang: {
    eyebrow: "Tentang ZTix",
    title: `Tentang ${SITE.name}`,
    lead: SITE.tagline,
    sections: [
      {
        heading: "Zona kursi bernomor & zona berdiri",
        paragraphs: [
          `${SITE.name} membantu penyelenggara event menjual tiket untuk dua jenis zona dalam satu event: zona kursi bernomor berbentuk grid (Reguler dan VIP) serta zona berdiri berbasis kuota.`,
          "Saat kamu memilih kursi atau jumlah tiket, kursi tersebut ditahan sementara selama proses pembayaran sehingga tidak mungkin terjual ganda ke pembeli lain.",
        ],
      },
      {
        heading: "E-ticket QR instan & check-in cepat",
        paragraphs: [
          "Begitu pembayaran diterima, e-ticket ber-QR terbit otomatis di halaman Tiket Saya dan dikirim ke kontak pemesan. Setiap QR unik dan hanya berlaku untuk satu kali check-in di pintu masuk.",
        ],
      },
    ],
  },
  "syarat-ketentuan": {
    eyebrow: "Ketentuan Penggunaan",
    title: "Syarat dan Ketentuan",
    lead: `Ketentuan umum pembelian dan penyelenggaraan event di platform ${SITE.name}.`,
    sections: [
      {
        heading: "Pemesanan & penahanan tiket",
        paragraphs: [
          "Satu pesanan hanya berlaku untuk satu zona tiket sesuai batas jumlah tiket per transaksi yang ditetapkan penyelenggara.",
          "Kursi atau kuota ditahan sementara (10–30 menit sesuai pengaturan event). Bila pembayaran tidak selesai sebelum waktu berakhir, pesanan menjadi kedaluwarsa otomatis dan tiket dikembalikan ke katalog.",
        ],
      },
      {
        heading: "Keabsahan e-ticket & check-in",
        paragraphs: [
          "Pembeli wajib menjaga kerahasiaan kode QR e-ticket. Penggandaan atau penyalahgunaan kode QR dapat mengakibatkan penolakan masuk oleh petugas check-in di venue.",
        ],
      },
    ],
  },
  "kebijakan-privasi": {
    eyebrow: "Privasi & Keamanan",
    title: "Kebijakan Privasi",
    lead: "Pengelolaan data pribadi mengikuti prinsip pelindungan data sesuai peraturan yang berlaku di Indonesia (UU PDP).",
    sections: [
      {
        heading: "Data yang kami kumpulkan",
        paragraphs: [
          "Saat checkout, kamu hanya diminta mengisi nama lengkap, email aktif, dan nomor WhatsApp untuk keperluan penerbitan dan pengiriman e-ticket serta koordinasi bila terjadi kendala pesanan.",
        ],
      },
      {
        heading: "Keamanan akun & QR",
        paragraphs: [
          "Sesi akun dilindungi cookie HttpOnly di sisi server, dan token QR e-ticket dihasilkan secara acak tanpa memuat data pribadi di dalam payload QR.",
          "Penyelenggara hanya memiliki akses ke data pembeli untuk event yang ia kelola sendiri.",
        ],
      },
    ],
  },
  "pengembalian-dana": {
    eyebrow: "Kebijakan Refund",
    title: "Pengembalian Dana",
    lead: `Prosedur penanganan pengembalian dana untuk pesanan di ${SITE.name}.`,
    sections: [
      {
        heading: "Pembayaran masuk setelah waktu tahan berakhir",
        paragraphs: [
          "Apabila pembayaranmu terkonfirmasi tepat setelah batas waktu berakhir dan kursi atau kuota sudah diambil pembeli lain, status pesanan akan tercatat sebagai Perlu Refund.",
          "Tim admin memantau antrean pesanan tersebut dan memproses pengembalian dana secara manual melalui dashboard penyedia pembayaran menggunakan kontak pemesan yang terdaftar.",
        ],
      },
      {
        heading: "Pembatalan event oleh penyelenggara",
        paragraphs: [
          "Tiket yang sudah lunas tidak dapat dibatalkan sepihak oleh pembeli. Bila event dibatalkan oleh penyelenggara, mekanisme pengembalian dana diinformasikan langsung oleh penyelenggara dan tim admin.",
        ],
      },
    ],
  },
};

export function InfoPage({ slug }: { slug: InfoSlug }) {
  const data = CONTENT[slug];
  return (
    <main className="page info-page">
      <nav className="breadcrumb" aria-label="Navigasi halaman">
        <Link to="/">Beranda</Link>
        <span aria-hidden="true">/</span>
        <span aria-current="page">{data.title}</span>
      </nav>

      <article className="panel info-card">
        <p className="auth-eyebrow">{data.eyebrow}</p>
        <h1>{data.title}</h1>
        <p className="info-card__lead">{data.lead}</p>

        <div className="info-card__sections">
          {data.sections.map((s) => (
            <section key={s.heading}>
              <h2>{s.heading}</h2>
              {s.paragraphs.map((p) => (
                <p key={p}>{p}</p>
              ))}
            </section>
          ))}
        </div>

        <div className="info-card__actions">
          <Link to="/events" className="btn btn--primary">
            Jelajah event
          </Link>
          <Link to="/" className="btn btn--outline">
            Kembali ke beranda
          </Link>
        </div>
      </article>
    </main>
  );
}
