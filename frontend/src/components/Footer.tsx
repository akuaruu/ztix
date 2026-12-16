import type { ReactNode } from "react";
import { Link } from "react-router-dom";
import type { PaymentMethod } from "../api/types";
import { methodLabel } from "../lib/format";
import { PaymentLogo } from "./PaymentLogo";
import logoUrl from "../assets/brand/logo-ztix.png";
import { SITE, waLink } from "../lib/site";
import { useSession } from "../lib/session";
import { InstagramIcon, MailIcon, TikTokIcon, WhatsAppIcon } from "./Icons";
 
interface FooterLink {
  label: string;
  to?: string;
  href?: string;
  icon?: ReactNode;
}
 
// Halaman ini belum ada di PRD bagian 11. Tambahkan route-nya, atau hapus entri yang belum siap.
const INFO_LINKS: FooterLink[] = [
  { label: "Tentang kami", to: "/tentang" },
  { label: "Syarat dan ketentuan", to: "/syarat-ketentuan" },
  { label: "Kebijakan privasi", to: "/kebijakan-privasi" },
  { label: "Pengembalian dana", to: "/pengembalian-dana" },
];
 
function FooterAnchor({ item }: { item: FooterLink }) {
  if (item.to) return <Link to={item.to}>{item.label}</Link>;
  const newTab = !item.href?.startsWith("mailto:");
  return (
    <a href={item.href} className="footer__link" {...(newTab ? { target: "_blank", rel: "noopener noreferrer" } : {})}>
      {item.icon}
      {item.label}
    </a>
  );
}
 
function FooterColumn({ title, items }: { title: string; items: FooterLink[] }) {
  if (items.length === 0) return null;
  return (
    <div>
      <h3>{title}</h3>
      <ul>{items.map((it) => <li key={it.label}><FooterAnchor item={it} /></li>)}</ul>
    </div>
  );
}
 
export function Footer() {
  const { user } = useSession();
 
  const contact: FooterLink[] = [
    ...(SITE.whatsapp ? [{ label: "CS WhatsApp", href: waLink(SITE.whatsapp), icon: <WhatsAppIcon /> }] : []),
    ...(SITE.email ? [{ label: SITE.email, href: `mailto:${SITE.email}`, icon: <MailIcon /> }] : []),
  ];
 
  // Belum login: Masuk dan Buat akun di paling atas. Sudah login: keduanya hilang.
  const buy: FooterLink[] = [
    ...(user ? [] : [{ label: "Masuk", to: "/auth?o=login" }, { label: "Buat akun", to: "/auth?o=register" }]),
    { label: "Jelajah event", to: "/events" },
    { label: "Tiket saya", to: "/tickets" },
    ...(SITE.guideBuyerUrl ? [{ label: "Panduan pembeli", href: SITE.guideBuyerUrl }] : []),
  ];
 
  // Penyelenggara tidak perlu diajak mendaftar lagi, sama seperti menu "Buat Event" di navbar.
  const sell: FooterLink[] = [
    ...(user?.role === "ORGANIZER" ? [] : [{ label: "Daftar sebagai Event Partner", to: "/partner/register" }]),
    { label: "Dashboard penyelenggara", to: "/organizer" },
    { label: "Check-in tiket", to: "/checkin" },
    ...(SITE.guideOrganizerUrl ? [{ label: "Panduan penyelenggara", href: SITE.guideOrganizerUrl }] : []),
  ];
 
  const social: FooterLink[] = [
    ...(SITE.instagram ? [{ label: "Instagram", href: SITE.instagram, icon: <InstagramIcon /> }] : []),
    ...(SITE.tiktok ? [{ label: "TikTok", href: SITE.tiktok, icon: <TikTokIcon /> }] : []),
  ];
 
  return (
    <footer className="footer">
      <div className="container">
        <div className="footer__card">
          <div className="footer__intro">
            <p className="footer__title">
              <img src={logoUrl} alt="" className="brand__logo" width={32} height={32} loading="lazy" decoding="async" />
              {SITE.name}
            </p>
            <p>{SITE.tagline}</p>
          </div>
 
          <div className="footer__cols">
            <FooterColumn title="Hubungi Kami" items={contact} />
            <FooterColumn title="Tautan" items={INFO_LINKS} />
            <FooterColumn title="Beli Tiket" items={buy} />
            <FooterColumn title="Jual Tiket" items={sell} />
            <FooterColumn title="Media Sosial" items={social} />
          </div>
 
          <div>
            <h3 id="footer-pay">Metode Pembayaran</h3>
            <ul className="footer__pay" aria-labelledby="footer-pay">
              {(Object.keys(methodLabel) as PaymentMethod[]).map((m) => (
                <li key={m} title={methodLabel[m]}><PaymentLogo method={m} /></li>
              ))}
            </ul>
          </div>
 
          <p className="footer__copy">© {new Date().getFullYear()} <strong>{SITE.name}</strong>. Seluruh hak cipta dilindungi.</p>
        </div>
      </div>
    </footer>
  );
}
 