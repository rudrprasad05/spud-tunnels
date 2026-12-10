import path from "node:path";
import react from "@vitejs/plugin-react";
import tailwindcss from "@tailwindcss/vite";
import { defineConfig, loadEnv } from "vite";

export default defineConfig(({ mode }) => {
  const env = loadEnv(mode, process.cwd(), "");
  const target = env.DASHBOARD_API_PROXY_TARGET || "https://127.0.0.1:7443";
  return {
    plugins: [react(), tailwindcss()],
    resolve: { alias: { "@": path.resolve(import.meta.dirname, "src") } },
    build: { outDir: "build", emptyOutDir: true, assetsInlineLimit: 0 },
    server: {
      proxy: {
        // The dev agent uses a self-signed certificate and checks that Origin
        // matches Host, so the proxy rewrites Origin to the target.
        "/api": { target, changeOrigin: true, secure: false, headers: { Origin: target } },
        "/health": { target, changeOrigin: true, secure: false },
      },
    },
  };
});
