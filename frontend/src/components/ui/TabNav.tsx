import type { ReactNode } from "react";
import { NavLink } from "react-router-dom";

export interface TabLink {
  to: string;
  label: ReactNode;
  /** true untuk tab indeks, agar tidak ikut aktif di path anaknya. */
  end?: boolean;
}

/**
 * Tab berbasis route. Setiap tab adalah tautan biasa, sehingga bisa dibuka di
 * tab baru, dibagikan, dan tombol kembali browser tetap bekerja.
 */
export function TabNav({ label, tabs }: { label: string; tabs: TabLink[] }) {
  return (
    <nav className="profile-tabs tab-nav" aria-label={label}>
      {tabs.map((t) => (
        <NavLink key={t.to} to={t.to} end={t.end} className={({ isActive }) => `profile-tab${isActive ? " is-active" : ""}`}>
          {t.label}
        </NavLink>
      ))}
    </nav>
  );
}
