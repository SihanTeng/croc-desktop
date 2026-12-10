import { defineConfig, Plugin } from "vite";
import react from "@vitejs/plugin-react";
import wails from "@wailsio/runtime/plugins/vite";

// The dev server needs what the production CSP in index.html forbids: the
// React Refresh preamble is an inline script, CSS arrives as injected
// <style> tags, and HMR talks over a WebSocket (also via `wails3 dev`).
const devCsp = [
  "default-src 'self'",
  "script-src 'self' 'unsafe-inline'",
  "style-src 'self' 'unsafe-inline'",
  "img-src 'self' data: blob:",
  "media-src 'self' data: blob:",
  "font-src 'self' data:",
  "connect-src 'self' ws: wss: http://localhost:* http://127.0.0.1:*",
  "object-src 'none'",
  "base-uri 'none'",
].join("; ");

function devContentSecurityPolicy(): Plugin {
  return {
    name: "dev-content-security-policy",
    apply: "serve",
    transformIndexHtml(html) {
      const out = html.replace(
        /(<meta\s+http-equiv="Content-Security-Policy"\s+content=")[^"]*(")/,
        `$1${devCsp}$2`
      );
      if (out === html) throw new Error("index.html: Content-Security-Policy meta tag not found");
      return out;
    },
  };
}

export default defineConfig({
  plugins: [react(), wails("./bindings"), devContentSecurityPolicy()],
  server: {
    host: "127.0.0.1",
    // Wails v3 dev mode defaults to 9245; keep 34115 if E2E/docs pin it via env
    port: Number(process.env.WAILS_VITE_PORT) || 34115,
    strictPort: true,
    watch: {
      // inotify misses bursts of rapid consecutive writes on this setup
      // (stale modules served after HMR); polling is cheap at this repo size
      usePolling: true,
      interval: 300,
    },
  },
});
