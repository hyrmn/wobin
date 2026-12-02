// Real end-to-end auth against the no-bypass server instance (port 8081,
// started by the runner WITHOUT WOBIN_DEV_AUTH_BYPASS). Every test here runs
// twice: once at 390px (mobile) and once at 1280px (desktop).

const uniqueEmail = () =>
  `e2e-${Date.now()}-${Math.floor(Math.random() * 1e6)}@wobin.test`;

export default {
  name: "auth",
  base: "auth",
  tests: [
    {
      name: "register, duplicate-email error, wrong password, login, logout",
      fn: async (t) => {
        const email = uniqueEmail();
        const password = "correct horse battery staple";

        // Unauthenticated visitors are redirected to /login by requireUser.
        t.open(`${t.base}/`);
        t.expectURL("/login");
        t.expectText("h1.page-title", "Sign in");

        // Register: an empty submit is blocked client-side (required fields).
        t.open(`${t.base}/register`);
        t.expectURL("/register");
        t.findRole("button", "click", "Create account");
        t.expectURL("/register"); // no navigation happened
        const validationMessage = t.evalJS(
          "document.querySelector('#email').validationMessage",
        );
        if (validationMessage === "") {
          throw new Error("expected a client-side validation message");
        }

        // Fill and submit: account is created and the session starts.
        t.fill("#name", "E2E Tester");
        t.fill("#email", email);
        t.fill("#password", password);
        t.findRole("button", "click", "Create account");
        t.expectURL("/");
        t.expectVisible('form[action="/logout"] button');
        t.expectVisible("[data-date]");

        // Server-side validation error: the same email again.
        t.open(`${t.base}/register`);
        t.fill("#name", "E2E Duplicate");
        t.fill("#email", email);
        t.fill("#password", password);
        t.findRole("button", "click", "Create account");
        t.expectURL("/register");
        t.expectTextContains(
          "p.error-banner",
          "That email is already registered.",
        );

        // The register/login pages render no header (and so no logout
        // button); go to the calendar to log out from there.
        t.open(`${t.base}/`);

        // Logout destroys the session; afterwards / redirects to /login.
        t.findRole("button", "click", "Log out");
        t.expectURL("/login");
        t.open(`${t.base}/`);
        t.expectURL("/login");

        // Login: wrong password shows the inline error, no redirect.
        t.fill("#email", email);
        t.fill("#password", "definitely-wrong");
        t.findRole("button", "click", "Sign in");
        t.expectURL("/login");
        t.expectTextContains(
          "p.error-banner",
          "Email or password is incorrect.",
        );

        // Login with the right password lands on the calendar, logged in.
        // The failed POST re-rendered the form with empty fields, so refill.
        t.fill("#email", email);
        t.fill("#password", password);
        t.findRole("button", "click", "Sign in");
        t.expectURL("/");
        t.expectVisible('form[action="/logout"] button');
        t.expectVisible("[data-date]");
      },
    },
    {
      name: "authenticated chrome adapts to the viewport",
      fn: async (t) => {
        // Register and land on the calendar, which carries both navigations.
        const email = uniqueEmail();
        t.open(`${t.base}/register`);
        t.fill("#name", "E2E Chrome");
        t.fill("#email", email);
        t.fill("#password", "correct horse battery staple");
        t.findRole("button", "click", "Create account");
        t.expectURL("/");

        if (t.viewport.width < 768) {
          // Fixed bottom navigation only; the top nav is hidden below md.
          t.expectVisible("nav.mobile-nav");
          t.expectHidden(".app-header nav");
        } else {
          t.expectVisible(".app-header nav");
          t.expectHidden("nav.mobile-nav");
        }
      },
    },
  ],
};
