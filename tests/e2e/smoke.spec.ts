import { test, expect } from "@playwright/test";

// Minimal smoke coverage for the scaffold. The qa agent extends these specs
// (never duplicates them) as features land.
test("login page renders", async ({ page }) => {
  await page.goto("/login");
  await expect(page.getByRole("heading", { name: /sign in/i })).toBeVisible();
});

test("calendar renders a month grid", async ({ page }) => {
  await page.goto("/");
  await expect(page.locator("[data-date]").first()).toBeVisible();
});
