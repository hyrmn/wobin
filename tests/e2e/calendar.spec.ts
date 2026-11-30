import { test, expect } from "@playwright/test";

// Calendar at /: month nav, day selection, status buttons, month counts.
// Runs at 390px (mobile: fixed state bar) and 1280px (desktop: state panel);
// both render the state controls, so tests target the :visible instance.

const MONTH = "2026-06"; // June 2026: starts on a Monday, 30 days
const DATE = "2026-06-10"; // a Wednesday
const ALT = "2026-06-17"; // another Wednesday, for the persistence test

const cell = (page, date: string) => page.locator(`[data-date="${date}"]`);
const stateBtn = (page, status: string) =>
  page.locator(`.state-btn--${status}:visible`);
const selectedLabel = page => page.locator(".state-label strong:visible");
const legendCount = (page, status: string) =>
  page.locator(`.legend-item:has-text("${capital(status)}") .legend-count`);

function capital(s: string) {
  return s.charAt(0).toUpperCase() + s.slice(1);
}

test("set, overwrite and clear a day", async ({ page }) => {
  await page.goto(`/?month=${MONTH}`);
  await expect(cell(page, DATE)).toBeVisible();

  // Normalise: clear whatever a previous run may have left on this date.
  await cell(page, DATE).click();
  await expect(selectedLabel(page)).toHaveText("10 Jun");
  await stateBtn(page, "clear").click();
  await expect(cell(page, DATE)).toHaveAttribute("data-status", "");
  // The selection survives the htmx swap, so this second tap deselects.
  await cell(page, DATE).click();
  await expect(selectedLabel(page)).toHaveText("no day picked");

  // Baseline server-rendered legend counts for this month.
  const officeBefore = Number(await legendCount(page, "office").innerText());
  const homeBefore = Number(await legendCount(page, "home").innerText());

  // Tap day, then tap a status: the grid is swapped with the new status.
  await cell(page, DATE).click();
  await expect(selectedLabel(page)).toHaveText("10 Jun");
  await stateBtn(page, "office").click();
  await expect(cell(page, DATE)).toHaveAttribute("data-status", "office");
  await expect(cell(page, DATE)).toHaveClass(/day--office/);
  await expect(legendCount(page, "office")).toHaveText(String(officeBefore + 1));

  // Overwrite with a second status. The selection survives the htmx swap,
  // so no re-tap of the day is needed.
  await stateBtn(page, "home").click();
  await expect(cell(page, DATE)).toHaveAttribute("data-status", "home");
  await expect(cell(page, DATE)).toHaveClass(/day--home/);
  await expect(legendCount(page, "office")).toHaveText(String(officeBefore));
  await expect(legendCount(page, "home")).toHaveText(String(homeBefore + 1));

  // Clear removes the status again.
  await stateBtn(page, "clear").click();
  await expect(cell(page, DATE)).toHaveAttribute("data-status", "");
  await expect(cell(page, DATE)).toHaveClass(/day--none/);
  await expect(legendCount(page, "home")).toHaveText(String(homeBefore));
});

test("tapping a day twice deselects it", async ({ page }) => {
  await page.goto(`/?month=${MONTH}`);

  await cell(page, ALT).click();
  await expect(selectedLabel(page)).toHaveText("17 Jun");
  await expect(stateBtn(page, "office")).toBeEnabled();

  await cell(page, ALT).click();
  await expect(selectedLabel(page)).toHaveText("no day picked");
  await expect(stateBtn(page, "office")).toBeDisabled();
});

test("month navigation swaps the grid", async ({ page }) => {
  await page.goto(`/?month=${MONTH}`);
  await expect(page.getByRole("heading", { name: "June 2026" })).toBeVisible();
  await expect(cell(page, "2026-06-01")).toBeVisible();
  await expect(page.locator("[data-date]").first()).toHaveAttribute(
    "data-date",
    "2026-06-01",
  );

  await page.getByRole("link", { name: "Next month" }).click();
  await expect(page.getByRole("heading", { name: "July 2026" })).toBeVisible();
  await expect(page.locator("[data-date]").first()).toHaveAttribute(
    "data-date",
    "2026-07-01",
  );

  await page.getByRole("link", { name: "Previous month" }).click();
  await expect(page.getByRole("heading", { name: "June 2026" })).toBeVisible();
});

test("a set status persists across reload", async ({ page }) => {
  await page.goto(`/?month=${MONTH}`);

  await cell(page, ALT).click();
  await stateBtn(page, "vacation").click();
  await expect(cell(page, ALT)).toHaveAttribute("data-status", "vacation");

  const vacBefore = Number(await legendCount(page, "vacation").innerText());
  await page.reload();
  await expect(cell(page, ALT)).toHaveAttribute("data-status", "vacation");
  await expect(cell(page, ALT)).toHaveClass(/day--vacation/);
  await expect(legendCount(page, "vacation")).toHaveText(String(vacBefore));

  // Leave the month clean.
  await cell(page, ALT).click();
  await stateBtn(page, "clear").click();
  await expect(cell(page, ALT)).toHaveAttribute("data-status", "");
});
