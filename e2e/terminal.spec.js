import { expect, test } from "@playwright/test";
import { freshAppPage } from "./helpers.mjs";

test.skip(process.platform === "win32", "hosting a shared terminal needs macOS or Linux");

test("shared terminal: host, type in the embedded terminal, stop sharing", async ({ page }) => {
  await freshAppPage(page);
  await page.click(".rail-item:has-text('Terminal')");
  await page.getByRole("button", { name: "Start sharing" }).click();

  // both invitations print the croc ssh join command
  const commands = page.locator(".terminal-invite .code-command");
  await expect(commands).toHaveCount(2);
  await expect(commands.first()).toContainText("croc ssh");
  await expect(page.getByText("Sharing your terminal")).toBeVisible();

  // keystrokes reach the shared shell and its output comes back
  await page.locator(".terminal-box").click();
  await page.keyboard.type("echo e2e-terminal-$((6*7))");
  await page.keyboard.press("Enter");
  await expect(page.locator(".terminal-box .xterm-rows")).toContainText("e2e-terminal-42", {
    timeout: 30_000,
  });

  await page.getByRole("button", { name: "Stop sharing" }).click();
  await expect(page.getByText("The shared terminal ended.")).toBeVisible({ timeout: 30_000 });
  await page.getByRole("button", { name: "Close" }).click();
  await expect(page.getByRole("button", { name: "Start sharing" })).toBeVisible();
});
