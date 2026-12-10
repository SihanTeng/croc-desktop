// Global teardown: drop the fixture workspace and, only for an app instance
// that run.sh booted itself (E2E_SANDBOX=1), reset its history/logs.
//
// An instance that was already running may be someone's real app with real
// history; the app has no snapshot/restore, so its data is left untouched
// (tests may still have added entries to it).
import { chromium } from "@playwright/test";
import { rmSync } from "node:fs";
import { APP_URL } from "./helpers.mjs";

export default async function globalTeardown(config) {
  rmSync(".e2e-tmp", { recursive: true, force: true });
  if (process.env.E2E_SANDBOX !== "1") {
    console.log(`teardown: ${APP_URL} was not started by run.sh; leaving its history/logs alone`);
    return;
  }
  // Same browser as the tests (playwright.config.js `use`): the system Chrome
  // locally, the bundled chromium in CI.
  const use = config.projects[0]?.use ?? {};
  const browser = await chromium.launch({ channel: use.channel });
  try {
    const page = await browser.newPage();
    await page.goto(APP_URL);
    await page.waitForFunction(() => window.go?.main?.App, null, { timeout: 30_000 });
    await page.evaluate(async () => {
      const app = window.go.main.App;
      // best-effort, in order; one failing call must not skip the rest
      for (const name of ["CancelTransfer", "ClearHistory", "ClearLogs"]) {
        try {
          await app[name]();
        } catch {
          // ignore
        }
      }
    });
  } finally {
    await browser.close();
  }
}
