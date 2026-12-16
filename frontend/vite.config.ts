import { defineConfig } from "vite";
import react from "@vitejs/plugin-react";

// Saat development, /api diteruskan ke backend Go agar cookie session tetap same-origin.
export default defineConfig({
  plugins: [react()],
  // .env frontend ada di root repo; backend memakai backend/.env sendiri.
  // Hanya variabel berawalan VITE_ yang diteruskan ke kode browser.
  envDir: "..",
  server: {
    port: 5173,
    proxy: { "/api": "http://localhost:8080" },
  },
  build: {
    outDir: "dist",
    sourcemap: false, // jangan kirim source map ke production
  },
});
