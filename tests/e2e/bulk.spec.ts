import { test, expect, type Page } from "@playwright/test";

// /bulk: date-range rows, the incomplete-row guard, and CSV import.
// Range dates are in November 2026 (Mon 2 - Fri 6 are all weekdays; the
// 10th/11th are Tue/Wed). No other spec touches November 2026.

type Range = { from: string; to: string; status: string };

async function fillRow(page: Page, i: number, r: Range) {
  await page.locator(`#from-${i}`).fill(r.from);
  await page.locator(`#to-${i}`).fill(r.to);
  await page.locator(`#status-${i}`).selectOption(r.status);
}

test("add and remove range rows", async ({ page }) => {
  await page.goto("/bulk");
  await expect(page.locator(".range-row")).toHaveCount(1);

  await page.getByRole("button", { name: "Add another row" }).click();
  await expect(page.locator(".range-row")).toHaveCount(2);
  await expect(page.locator("#from-1")).toBeVisible();

  await page
    .locator(".range-row")
    .nth(1)
    .getByRole("button", { name: "Remove row" })
    .click();
  await expect(page.locator(".range-row")).toHaveCount(1);
  await expect(page.locator("#from-1")).toHaveCount(0);
});

test("incomplete row guard blocks the request and shows the alert", async ({
  page,
}) => {
  // Every POST to /bulk/ranges is counted; the guard must prevent all of them.
  let posts = 0;
  page.on("request", (req) => {
    if (req.method() === "POST" && req.url().includes("/bulk/ranges")) posts++;
  });

  await page.goto("/bulk");
  // Row 1 filled, row 2 left empty, row 3 filled: the guard only fires when
  // an empty row sits ABOVE a filled one (a trailing empty row is dropped by
  // design, both client and server).
  await fillRow(page, 0, {
    from: "2026-11-02",
    to: "2026-11-04",
    status: "office",
  });
  await page.getByRole("button", { name: "Add another row" }).click();
  await page.getByRole("button", { name: "Add another row" }).click();
  await fillRow(page, 2, {
    from: "2026-11-05",
    to: "2026-11-06",
    status: "office",
  });

  await page.getByRole("button", { name: "Apply ranges" }).click();

  const alert = page.locator("[data-bulk-error]");
  await expect(alert).toBeVisible();
  await expect(alert).toContainText(
    "Row 2 is empty. Fill it in or remove it before the row below.",
  );
  await expect(page.locator(".result-card")).toHaveCount(0);
  // The htmx:configRequest guard runs synchronously on submit; give any
  // (wrongly) fired request a moment to surface before asserting none did.
  await page.waitForTimeout(300);
  expect(posts).toBe(0);

  // Removing the empty row unblocks the submit.
  await page
    .locator(".range-row")
    .nth(1)
    .getByRole("button", { name: "Remove row" })
    .click();
  await page.getByRole("button", { name: "Apply ranges" }).click();

  const result = page.locator(".result-card");
  await expect(result).toBeVisible();
  await expect(result).toContainText("Done");
  await expect(result).toContainText("Applied");
  // Mon 2 - Fri 6 November 2026, weekends skipped: 5 days.
  await expect(result).toContainText("5 day(s)");
  await expect(result).not.toHaveClass(/is-error/);
});

test("CSV upload happy path", async ({ page }) => {
  await page.goto("/bulk");

  const csv = "date,status\n2026-11-10,vacation\n2026-11-11,vacation\n";
  await page
    .locator("#csv-file")
    .setInputFiles({
      name: "e2e-import.csv",
      mimeType: "text/csv",
      buffer: Buffer.from(csv),
    });
  await page.getByRole("button", { name: "Upload CSV" }).click();

  const result = page.locator(".result-card");
  await expect(result).toBeVisible();
  await expect(result).toContainText("Done");
  await expect(result).toContainText("Applied");
  await expect(result).toContainText("2 day(s)");
  await expect(result).not.toHaveClass(/is-error/);
});
