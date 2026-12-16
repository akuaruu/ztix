import { ApiError } from "../api/client";

/** Pesan error dari backend (sudah berbahasa Indonesia), atau teks cadangan. */
export const errorText = (err: unknown, fallback: string) =>
  err instanceof ApiError && err.body?.message ? err.body.message : fallback;

/**
 * Endpoint yang belum dibuat di backend dijawab 404 "endpoint tidak ditemukan"
 * oleh handler /api/ (atau 405 bila path ada tetapi method-nya belum). Halaman
 * memakai ini untuk menampilkan keadaan "belum tersedia" alih-alih error umum.
 */
export function isMissingEndpoint(err: unknown) {
  if (!(err instanceof ApiError)) return false;
  return err.status === 405 || (err.status === 404 && /endpoint/i.test(err.body?.message ?? ""));
}
