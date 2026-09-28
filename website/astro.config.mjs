import { defineConfig } from "astro/config";

export default defineConfig({
  site: "https://croc-desktop.brighteng.org",
  output: "static",
  trailingSlash: "always",
  devToolbar: { enabled: false },
});
