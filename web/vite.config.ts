import { defineConfig } from "vite";
import react from "@vitejs/plugin-react";

// Two builds from one source tree:
//   vite build                → dist/        the website (embedded by the Go server)
//   vite build --mode plugin  → ../plugin/ui the Silo plug-in's page (embedded by the plug-in)
export default defineConfig(({ mode }) => {
  if (mode === "plugin") {
    return {
      plugins: [react()],
      // The page is served under /api/v2/plugin-content/plugins/<id>/ in Silo.
      base: "./",
      publicDir: false,
      build: {
        outDir: "../plugin/ui",
        emptyOutDir: true,
        rollupOptions: { input: "plugin.html" },
      },
    };
  }
  const backend = process.env.BADGARR_BACKEND || "http://localhost:7979";
  return {
    plugins: [react()],
    build: { outDir: "dist", emptyOutDir: true, rollupOptions: { input: "index.html" } },
    server: {
      proxy: Object.fromEntries(["/api", "/auth", "/sync", "/pair", "/healthz"].map((p) => [p, backend])),
    },
  };
});
