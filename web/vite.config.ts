import { existsSync, readFileSync } from "node:fs";
import { fileURLToPath } from "node:url";
import { defineConfig, type Plugin } from "vite";
import react from "@vitejs/plugin-react";

// The badge maker's icons: Phosphor (MIT, phosphoricons.com). Each weight is
// one module of [name, search words, SVG path] rows, which the maker loads
// only when it shows that weight.
function phosphor(): Plugin {
  const PREFIX = "virtual:phosphor/";
  const WEIGHTS = ["regular", "bold", "fill"];
  const assets = fileURLToPath(new URL("./node_modules/@phosphor-icons/core/assets/", import.meta.url));
  return {
    name: "badgarr-phosphor",
    resolveId(id) {
      if (id.startsWith(PREFIX) && WEIGHTS.includes(id.slice(PREFIX.length))) return "\0" + id;
    },
    async load(id) {
      if (!id.startsWith("\0" + PREFIX)) return;
      const w = id.slice(PREFIX.length + 1);
      const { icons } = (await import("@phosphor-icons/core")) as { icons: { name: string; tags: string[]; categories: string[] }[] };
      const rows: [string, string, string][] = [];
      for (const i of icons) {
        const file = `${assets}${w}/${i.name}${w === "regular" ? "" : "-" + w}.svg`;
        if (!existsSync(file)) continue;
        const d = [...readFileSync(file, "utf8").matchAll(/ d="([^"]+)"/g)].map((m) => m[1]).join("");
        if (d) rows.push([i.name, [...i.tags, ...i.categories].filter((t) => !t.startsWith("*")).join(" ").toLowerCase(), d]);
      }
      return "export default " + JSON.stringify(rows);
    },
  };
}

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
    plugins: [react(), phosphor()],
    // The icon sets (about 700 kB each) load only when the maker shows them.
    build: { outDir: "dist", emptyOutDir: true, chunkSizeWarningLimit: 800, rollupOptions: { input: "index.html" } },
    server: {
      proxy: Object.fromEntries(["/api", "/auth", "/sync", "/pair", "/healthz"].map((p) => [p, backend])),
    },
  };
});
