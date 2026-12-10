import { defineConfig } from "astro/config";

export default defineConfig({
  site: "https://croc-desktop.brighteng.org",
  output: "static",
  trailingSlash: "always",
  devToolbar: { enabled: false },
  // Emit CSS as files, never inline <style>, so public/_headers can keep a
  // strict Content-Security-Policy (style-src 'self' + Google Fonts, no
  // 'unsafe-inline'). External origins in use: fonts.googleapis.com (CSS) and
  // fonts.gstatic.com (font files); update the CSP if that changes.
  build: { inlineStylesheets: "never" },
});
