import { test, expect } from "@playwright/test";

// /report: year table with per-month counts and the CSV download.
// The year 2025 is owned by this spec: it seeds Mon 3 - Wed 5 March 2025
// (3 office days) through the real /bulk UI and asserts the report matches.
// No other spec writes to 2025.

const YEAR = 2025;

async function seedMarch(page) {
  await page.goto("/bulk");
  await page.locator("#from-0").fill("2025-03-03");
  await page.locator("#to-0").fill("2025-03-05");
  await page.locator("#status-0").selectOption("office");
  await page.getByRole("button", { name: "Apply ranges" }).click();
  const result = page.locator(".result-card");
  await expect(result).toContainText("Done");
  await expect(result).toContainText("3 day(s)");
}

test("year table shows seeded month counts", async ({ page }) => {
  await seedMarch(page);

  await page.goto(`/report?year=${YEAR}`);
  await expect(
    page.getByRole("heading", { name: `Report ${YEAR}` }),
  ).toBeVisible();

  const rows = page.locator("#report-rows tr");
  await expect(rows).toHaveCount(12);

  // March is the third row: 0 home, 3 office, 0 vacation, 0 sick.
  const march = rows.nth(2);
  await expect(march).toHaveAttribute("data-office", "3");
  await expect(march.locator("td")).toHaveText(["0", "3", "0", "0"]);

  // The footer totals are the client-side sum of the month rows.
  for (const key of ["home", "office", "vacation", "sick"]) {
    const sum = await rows.evaluateAll(
      (trs, k) =>
        trs.reduce((acc, tr) => acc + Number((tr as HTMLElement).dataset[k] ?? 0), 0),
      key,
    );
    await expect(page.locator(`[data-total="${key}"]`)).toHaveText(String(sum));
  }
  await expect(page.locator('[data-total="office"]')).toHaveText("3");

  // Year navigation steps by one year in each direction.
  await page.getByRole("link", { name: "Next year" }).click();
  await expect(
    page.getByRole("heading", { name: "Report 2026" }),
  ).toBeVisible();
  await page.getByRole("link", { name: "Previous year" }).click();
  await expect(
    page.getByRole("heading", { name: `Report ${YEAR}` }),
  ).toBeVisible();
});

test("CSV download responds and matches the table", async ({ page }) => {
  await seedMarch(page);

  await page.goto(`/report?year=${YEAR}`);
  const link = page.getByRole("link", { name: "Download CSV" });
  await expect(link).toHaveAttribute("href", `/report.csv?year=${YEAR}`);

  // page.request shares the browser session cookies, so the CSV link is
  // fetched exactly as a browser would.
  const res = await page.request.get(`/report.csv?year=${YEAR}`);
  expect(res.status()).toBe(200);
  expect(res.headers()["content-type"]).toContain("text/csv");
  const body = await res.text();
  expect(body).toContain("month,home,office,vacation,sick");
  expect(body).toContain("March,0,3,0,0");
  expect(body).toContain("Total,0,3,0,0");
});
