const EMAIL_RE = /^[^\s@]+@[^\s@]+\.[^\s@]{2,}$/;

const DOMAIN_SUGGESTIONS: Record<string, string> = {
  "gmai.com": "@gmail.com",
  "gmial.com": "@gmail.com",
  "gmal.com": "@gmail.com",
  "gamil.com": "@gmail.com",
  "gnail.com": "@gmail.com",
  "gmaill.com": "@gmail.com",
  "gmail.co": "@gmail.com",
  "gmail.cm": "@gmail.com",
  "gmail.con": "@gmail.com",
  "gmail.id": "@gmail.com",
  "gmeil.com": "@gmail.com",
  "yaho.com": "@yahoo.com",
  "yahoo.co": "@yahoo.com",
  "yhoo.com": "@yahoo.com",
  "outlok.com": "@outlook.com",
  "outllok.com": "@outlook.com",
  "hotmal.com": "@hotmail.com",
  "hotmial.com": "@hotmail.com",
};

export function validateFullName(value: string): string {
  const trimmed = value.trim();
  if (!trimmed) return "Nama lengkap wajib diisi.";
  if (trimmed.length < 2) return "Nama lengkap minimal 2 karakter.";
  if (trimmed.length > 100) return "Nama lengkap maksimal 100 karakter.";
  if (!/[a-zA-Z\u00C0-\u024F]/.test(trimmed)) {
    return "Masukkan nama lengkap sesuai KTP atau identitas resmi.";
  }
  return "";
}

export function validateEmail(value: string): string {
  const trimmed = value.trim();
  if (!trimmed) return "Email wajib diisi.";
  if (!EMAIL_RE.test(trimmed)) {
    return "Masukkan alamat email yang valid (contoh: nama@gmail.com).";
  }
  const domain = trimmed.split("@")[1]?.toLowerCase() ?? "";
  const suggestion = DOMAIN_SUGGESTIONS[domain];
  if (suggestion) {
    return `Domain email tampak salah ketik. Maksud kamu ${suggestion}?`;
  }
  return "";
}

export function normalizeIndonesianDigits(raw: string): string {
  let d = raw.replace(/\D/g, "");
  if (d.startsWith("62") && d.length > 9) {
    d = d.slice(2);
  }
  if (d.startsWith("0")) {
    d = d.slice(1);
  }
  return d;
}

export function validatePhoneDigits(digits: string): string {
  const clean = normalizeIndonesianDigits(digits);
  if (!clean) return "Nomor handphone wajib diisi.";
  if (clean.length < 8 || clean.length > 13) {
    return "Masukkan nomor handphone aktif 8–13 digit setelah +62 (contoh: 81234567890).";
  }
  return "";
}

export function toBackendPhone(digits: string): string {
  const clean = normalizeIndonesianDigits(digits);
  return clean ? `+62${clean}` : "";
}
