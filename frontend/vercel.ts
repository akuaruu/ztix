/// <reference types="node" />
import type { VercelConfig } from "@vercel/config/v1";

const backend = process.env.BACKEND_URL; // tanpa "/" di akhir
if (!backend) throw new Error("BACKEND_URL belum diset"); // gagalkan build

export const config: VercelConfig = {
  rewrites: [
    { source: "/api/:path*", destination: `${backend}/api/:path*` },
    { source: "/healthz", destination: `${backend}/healthz` },
    { source: "/(.*)", destination: "/index.html" },
  ],
};