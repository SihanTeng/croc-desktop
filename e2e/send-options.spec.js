import { expect, test } from "@playwright/test";
import { freshAppPage, spawnPeer, uniqueCode } from "./helpers.mjs";

test("custom code: the share card shows the CLI command and a peer receives", async ({ page }) => {
  await freshAppPage(page);
  const code = uniqueCode("custom");

  await page.click(".segment:has-text('Text')");
  await page.fill(".text-input", "sent under a custom code");
  await page.fill(".custom-code-input", "abc");
  await expect(page.locator("text=The code must be at least 6 characters.")).toBeVisible();
  await expect(page.getByRole("button", { name: "Send text" })).toBeDisabled();

  await page.fill(".custom-code-input", code);
  await page.getByRole("button", { name: "Send text" }).click();

  await expect(page.locator(".code-phrase")).toHaveText(code);
  // the same receive command croc send prints, with the sandbox relay flags
  await expect(page.locator(".code-command")).toContainText("croc --relay ");
  await expect(page.locator(".code-command")).toContainText(` ${code}`);
  await expect(page.locator(".code-qr")).toBeVisible();
  await expect(page.getByRole("button", { name: "Copy link" })).toBeVisible();

  const recv = spawnPeer("recv", [code, ".e2e-tmp/recv-custom"], { waitFor: "RECEIVE OK" });
  await expect(page.locator(".status-ok")).toBeVisible({ timeout: 90_000 });
  await recv.waitReady;
});

test("stored mode explains its limits and hides the custom code", async ({ page }) => {
  await freshAppPage(page);
  await page.getByText("Upload as a stored link", { exact: false }).click();
  await expect(page.locator(".custom-code-input")).toHaveCount(0);
  await expect(page.getByText("Folders must be zipped first.", { exact: false })).toBeVisible();
  await expect(page.getByRole("button", { name: "Upload" })).toBeDisabled();
});
