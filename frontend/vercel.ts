/// <reference types="node" />
import { routes, type VercelConfig } from "@vercel/config/v1";

const backend = process.env.BACKEND_URL?.replace(/\/+$/, "");
if (!backend) throw new Error("BACKEND_URL belum diset");

export const config: VercelConfig = {
  rewrites: [
    routes.rewrite("/api/:path*", `${backend}/api/:path*`),
    routes.rewrite("/healthz", `${backend}/healthz`),
    routes.rewrite("/(.*)", "/index.html"),
  ],
};