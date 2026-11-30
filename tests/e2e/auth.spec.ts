import { test, expect } from "@playwright/test";

// Real end-to-end auth against the no-bypass server instance (port 8081,
// started by playwright.config.ts WITHOUT WOBIN_DEV_AUTH_BYPASS). Every test
// here runs twice: once at 390px ("mobile" project), once at 1280px
// ("desktop" project).
test.use({ baseURL: process.env.WOBIN_E2E_AUTH_URL ?? "http://127.0.0.1:8081" });

const uniqueEmail = () =>
  `e2e-${Date.now()}-${Math.floor(Math.random() * 1e6)}@wobin.test`;

test("register, duplicate-email error, wrong password, login, logout", async ({
  page,
}) => {
  const email = uniqueEmail();
  const password = "correct horse battery staple";

  // Unauthenticated visitors are redirected to /login by requireUser.
  await page.goto("/");
  await expect(page).toHaveURL(/\/login$/);
  await expect(page.getByRole("heading", { name: /sign in/i })).toBeVisible();

  // Register: an empty submit is blocked client-side (required fields).
  await page.goto("/register");
  await expect(page).toHaveURL(/\/register$/);
  await page.getByRole("button", { name: "Create account" }).click();
  await expect(page).toHaveURL(/\/register$/); // no navigation happened
  const emailInput = page.locator("#email");
  const validationMessage = await emailInput.evaluate(
    (el) => (el as HTMLInputElement).validationMessage,
  );
  expect(validationMessage).not.toBe("");

  // Fill and submit: account is created and the session starts.
  await page.getByLabel("Name").fill("E2E Tester");
  await emailInput.fill(email);
  await page.getByLabel("Password").fill(password);
  await page.getByRole("button", { name: "Create account" }).click();
  await expect(page).toHaveURL(/\/$/);
  await expect(page.getByRole("button", { name: "Log out" })).toBeVisible();
  await expect(page.locator("[data-date]").first()).toBeVisible();

  // Server-side validation error: the same email again.
  await page.goto("/register");
  await page.getByLabel("Name").fill("E2E Duplicate");
  await page.getByLabel("Email").fill(email);
  await page.getByLabel("Password").fill(password);
  await page.getByRole("button", { name: "Create account" }).click();
  await expect(page).toHaveURL(/\/register$/);
  await expect(page.getByRole("alert")).toContainText(
    "That email is already registered.",
  );

  // The register/login pages render no header (and so no logout button);
  // go to the calendar to log out from there.
  await page.goto("/");

  // Logout destroys the session; afterwards / redirects to /login again.
  await page.getByRole("button", { name: "Log out" }).click();
  await expect(page).toHaveURL(/\/login$/);
  await page.goto("/");
  await expect(page).toHaveURL(/\/login$/);

  // Login: wrong password shows the inline error, no redirect.
  await page.getByLabel("Email").fill(email);
  await page.getByLabel("Password").fill("definitely-wrong");
  await page.getByRole("button", { name: "Sign in" }).click();
  await expect(page).toHaveURL(/\/login$/);
  await expect(page.getByRole("alert")).toContainText(
    "Email or password is incorrect.",
  );

  // Login with the right password lands on the calendar, logged in.
  // The failed POST re-rendered the form with empty fields, so refill both.
  await page.getByLabel("Email").fill(email);
  await page.getByLabel("Password").fill(password);
  await page.getByRole("button", { name: "Sign in" }).click();
  await expect(page).toHaveURL(/\/$/);
  await expect(page.getByRole("button", { name: "Log out" })).toBeVisible();
  await expect(page.locator("[data-date]").first()).toBeVisible();
});

test("authenticated chrome adapts to the viewport", async ({ page }) => {
  // Register and land on the calendar, which carries both navigations.
  const email = uniqueEmail();
  await page.goto("/register");
  await page.getByLabel("Name").fill("E2E Chrome");
  await page.getByLabel("Email").fill(email);
  await page.getByLabel("Password").fill("correct horse battery staple");
  await page.getByRole("button", { name: "Create account" }).click();
  await expect(page).toHaveURL(/\/$/);

  const width = page.viewportSize()?.width ?? 0;
  if (width < 768) {
    // Fixed bottom navigation only; the top nav is hidden below md.
    await expect(page.locator("nav.mobile-nav")).toBeVisible();
    await expect(page.locator(".app-header nav")).toBeHidden();
  } else {
    await expect(page.locator(".app-header nav")).toBeVisible();
    await expect(page.locator("nav.mobile-nav")).toBeHidden();
  }
});
