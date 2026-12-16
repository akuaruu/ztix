import { useEffect, useRef, useState, type RefObject } from "react";
import { Link, NavLink, useLocation } from "react-router-dom";
import type { User } from "../api/types";
import logoUrl from "../assets/brand/logo-ztix.png";
import { SITE, waLink } from "../lib/site";
import { CATEGORIES } from "../lib/eventUi";
import { useSession } from "../lib/session";
import { ChevronDownIcon, CloseIcon, MailIcon, MenuIcon, PhoneIcon } from "./Icons";
 
interface MenuLink {
  label: string;
  to?: string;
  href?: string;
}
 
function MenuAnchor({ item, onClick }: { item: MenuLink; onClick?: () => void }) {
  if (item.href) {
    return <a href={item.href} target="_blank" rel="noopener noreferrer" onClick={onClick}>{item.label}</a>;
  }
  return <Link to={item.to ?? "/"} onClick={onClick}>{item.label}</Link>;
}
 
/** Tutup menu saat klik di luar, tekan Escape, atau fokus pindah keluar. */
function useDismiss(open: boolean, close: () => void, ref: RefObject<HTMLElement>) {
  useEffect(() => {
    if (!open) return;
    const onDown = (e: MouseEvent) => {
      if (!ref.current?.contains(e.target as Node)) close();
    };
    const onKey = (e: KeyboardEvent) => {
      if (e.key === "Escape") close();
    };
    document.addEventListener("mousedown", onDown);
    document.addEventListener("keydown", onKey);
    return () => {
      document.removeEventListener("mousedown", onDown);
      document.removeEventListener("keydown", onKey);
    };
  }, [open, close, ref]);
}
 
function NavDropdown({ label, items }: { label: string; items: MenuLink[] }) {
  const [open, setOpen] = useState(false);
  const ref = useRef<HTMLDivElement>(null);
  useDismiss(open, () => setOpen(false), ref);
 
  return (
    <div
      ref={ref}
      className="nav-item"
      onMouseEnter={() => setOpen(true)}
      onMouseLeave={() => setOpen(false)}
      onBlur={(e) => {
        if (!e.currentTarget.contains(e.relatedTarget)) setOpen(false);
      }}
    >
      <button type="button" className="nav-trigger" aria-expanded={open} aria-haspopup="true" onClick={() => setOpen(true)}>
        {label}
        <ChevronDownIcon />
      </button>
      {open && (
        <ul className="nav-menu">
          {items.map((it) => (
            <li key={it.label}><MenuAnchor item={it} onClick={() => setOpen(false)} /></li>
          ))}
        </ul>
      )}
    </div>
  );
}
 
/** "Aruden Goldy" -> "AG". Satu kata -> satu huruf. */
function initials(name: string) {
  const parts = name.trim().split(/\s+/).filter(Boolean);
  return parts.slice(0, 2).map((p) => p[0]).join("").toUpperCase() || "?";
}
 
function AccountMenu({
  user,
  roleLink,
  onLogout,
}: {
  user: User;
  roleLink: { to: string; label: string } | null;
  onLogout: () => void;
}) {
  const [open, setOpen] = useState(false);
  const ref = useRef<HTMLDivElement>(null);
  useDismiss(open, () => setOpen(false), ref);

  return (
    <div
      ref={ref}
      className="nav-item"
      onBlur={(e) => {
        if (!e.currentTarget.contains(e.relatedTarget)) setOpen(false);
      }}
    >
      {/* Nama bisa disembunyikan di layar sempit, jadi nama aksesibel selalu memuat nama lengkap */}
      <button
        type="button"
        className="account"
        aria-expanded={open}
        aria-haspopup="true"
        aria-label={`Akun ${user.name}`}
        onClick={() => setOpen((o) => !o)}
      >
        <span className="avatar" aria-hidden="true">{initials(user.name)}</span>
        <span className="account__name" aria-hidden="true">{user.name}</span>
        <ChevronDownIcon />
      </button>
      {open && (
        <div className="nav-menu nav-menu--end nav-menu--account">
          <div className="account-dropdown__head">
            <strong className="account-dropdown__name">{user.name}</strong>
            <span className="account-dropdown__meta">
              <MailIcon width={15} height={15} />
              <span>{user.email}</span>
            </span>
            <span className="account-dropdown__meta">
              <PhoneIcon width={15} height={15} />
              <span>{user.phone?.trim() || "-"}</span>
            </span>
          </div>
          <ul className="account-dropdown__list">
            {roleLink && (
              <li>
                <Link to={roleLink.to} onClick={() => setOpen(false)}>
                  {roleLink.label}
                </Link>
              </li>
            )}
            <li>
              <Link to="/profile" onClick={() => setOpen(false)}>
                Pengaturan Akun
              </Link>
            </li>
            <li className="account-dropdown__logout">
              <button
                type="button"
                className="nav-logout-btn"
                onClick={() => {
                  setOpen(false);
                  onLogout();
                }}
              >
                Keluar
              </button>
            </li>
          </ul>
        </div>
      )}
    </div>
  );
}
 
export function Navbar() {
  const { user, logout } = useSession();
  const [mobileOpen, setMobileOpen] = useState(false);
  const { pathname } = useLocation();
 
  useEffect(() => setMobileOpen(false), [pathname]);
 
  const groups: { label: string; items: MenuLink[] }[] = [
    {
      label: "Event",
      items: [{ label: "Semua event", to: "/events" }, ...CATEGORIES.map((c) => ({ label: c.label, to: `/events?category=${c.slug}` }))],
    },
    {
      label: "Buat Event",
      items:
        user?.role === "ORGANIZER"
          ? [
              { label: "Dashboard Event Partner", to: "/organizer" },
              { label: "Transaksi", to: "/organizer/transactions" },
              { label: "Buat event baru", to: "/organizer/events/new" },
            ]
          : [
              { label: "Daftar sebagai Event Partner", to: "/partner/register" },
              { label: "Masuk ke dashboard", to: "/organizer" },
            ],
    },
    {
      label: "Panduan",
      items: [
        ...(SITE.guideBuyerUrl ? [{ label: "Panduan pembeli", href: SITE.guideBuyerUrl }] : []),
        ...(SITE.guideOrganizerUrl ? [{ label: "Panduan penyelenggara", href: SITE.guideOrganizerUrl }] : []),
      ],
    },
    {
      label: "Hubungi Kami",
      items: [
        ...(SITE.whatsapp ? [{ label: "WhatsApp", href: waLink(SITE.whatsapp) }] : []),
        ...(SITE.email ? [{ label: "Email", href: `mailto:${SITE.email}` }] : []),
      ],
    },
  ].filter((g) => g.items.length > 0);
 
  // Tautan sesuai role. Di desktop dipindah ke menu akun, di ponsel tampil di menu utama.
  const roleLink =
    user?.role === "BUYER" ? { to: "/transactions", label: "Transaksi & Tiketku" }
    : user?.role === "CHECKIN_STAFF" ? { to: "/checkin", label: "Check-in" }
    : user?.role === "ADMIN" ? { to: "/admin", label: "Admin" }
    : user?.role === "ORGANIZER" ? { to: "/organizer", label: "Dashboard" }
    : null;
 
  return (
    <header className="navbar">
      <div className="navbar__inner container">
        <Link to="/" className="brand" aria-label={`${SITE.name} beranda`}>
          <img src={logoUrl} alt="" className="brand__logo" width={32} height={32} decoding="async" />
          <span>{SITE.name}</span>
        </Link>
 
        <nav className="navbar__links" aria-label="Utama">
          <NavLink to="/" end className="nav-link">Beranda</NavLink>
          {groups.map((g) => <NavDropdown key={g.label} label={g.label} items={g.items} />)}
        </nav>
 
        <div className="navbar__actions">
          {user ? (
            <AccountMenu user={user} roleLink={roleLink} onLogout={logout} />
          ) : (
            <>
              <Link to="/auth?o=login" className="btn btn--outline">Masuk</Link>
              <Link to="/auth?o=register" className="btn btn--primary">Daftar</Link>
            </>
          )}
        </div>
 
        <button
          type="button"
          className="navbar__toggle"
          aria-label={mobileOpen ? "Tutup menu" : "Buka menu"}
          aria-expanded={mobileOpen}
          aria-controls="menu-mobile"
          onClick={() => setMobileOpen((o) => !o)}
        >
          {mobileOpen ? <CloseIcon /> : <MenuIcon />}
        </button>
      </div>
 
      {mobileOpen && (
        <nav id="menu-mobile" className="mobile-menu" aria-label="Menu seluler">
          <div className="container">
            {user && (
              <div className="mobile-menu__user">
                <span className="avatar" aria-hidden="true">{initials(user.name)}</span>
                <span>{user.name}</span>
              </div>
            )}
            <Link to="/">Beranda</Link>
            {roleLink && <Link to={roleLink.to}>{roleLink.label}</Link>}
            {user && <Link to="/profile">Pengaturan Akun</Link>}
            {groups.map((g) => (
              <details key={g.label}>
                <summary>{g.label}<ChevronDownIcon /></summary>
                <ul>
                  {g.items.map((it) => <li key={it.label}><MenuAnchor item={it} /></li>)}
                </ul>
              </details>
            ))}
            <div className="mobile-menu__actions">
              {user ? (
                <button type="button" className="btn btn--outline" onClick={logout}>Keluar</button>
              ) : (
                <>
                  <Link to="/auth?o=login" className="btn btn--outline">Masuk</Link>
                  <Link to="/auth?o=register" className="btn btn--primary">Daftar</Link>
                </>
              )}
            </div>
          </div>
        </nav>
      )}
    </header>
  );
}
 