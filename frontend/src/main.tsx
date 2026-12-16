import { StrictMode } from "react";
import { createRoot } from "react-dom/client";
import { RouterProvider } from "react-router-dom";
import { router } from "./app/router";
import { SessionProvider } from "./lib/session";
import "@fontsource-variable/plus-jakarta-sans";
import "./styles/tokens.css";
import "./styles/app.css";

// Struktur route ada di src/app/router.tsx, guard role di src/app/guards.tsx.
createRoot(document.getElementById("root")!).render(
  <StrictMode>
    <SessionProvider>
      <RouterProvider router={router} />
    </SessionProvider>
  </StrictMode>,
);
