/**
 * Redirect setelah login hanya boleh ke path internal, untuk mencegah open
 * redirect (05-standar-keamanan). Menolak "//host", backslash, dan URL absolut.
 */
export function isInternalPath(value: string | null): value is string {
  if (!value || !value.startsWith("/") || value.startsWith("//") || value.includes("\\")) return false;
  try {
    return new URL(value, window.location.origin).origin === window.location.origin;
  } catch {
    return false;
  }
}

/** Path tujuan setelah login, termasuk query string, untuk parameter ?next=. */
export const nextParam = (pathname: string, search: string) => `next=${encodeURIComponent(`${pathname}${search}`)}`;
