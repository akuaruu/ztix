// Operasi file untuk Makefile. Ditulis dengan Node agar Makefile tidak bergantung
// pada rm/cp milik shell POSIX, sehingga `make` juga jalan di Windows (cmd.exe).
//
//   node scripts/tasks.mjs sync-webui   salin frontend/dist ke folder embed backend
//   node scripts/tasks.mjs clean        hapus hasil build, kembalikan placeholder
import { cpSync, existsSync, mkdirSync, rmSync, writeFileSync } from "node:fs";

const WEBUI_DIST = "backend/internal/webui/dist";
const PLACEHOLDER = `<!doctype html>
<html lang="id"><head><meta charset="utf-8"><title>ZTix</title></head>
<body><p>Frontend belum di-build. Jalankan <code>make web</code> lalu build ulang backend.</p></body></html>
`;

const rm = (p) => rmSync(p, { recursive: true, force: true });

switch (process.argv[2]) {
  case "sync-webui":
    if (!existsSync("frontend/dist/index.html")) {
      console.error("frontend/dist belum ada. Jalankan `npm run build` di frontend dulu.");
      process.exit(1);
    }
    rm(WEBUI_DIST);
    cpSync("frontend/dist", WEBUI_DIST, { recursive: true });
    break;
  case "clean":
    for (const p of ["bin", "frontend/dist", "frontend/tsconfig.tsbuildinfo"]) rm(p);
    rm(WEBUI_DIST);
    mkdirSync(WEBUI_DIST, { recursive: true });
    writeFileSync(`${WEBUI_DIST}/index.html`, PLACEHOLDER);
    break;
  default:
    console.error("pemakaian: node scripts/tasks.mjs sync-webui|clean");
    process.exit(2);
}
