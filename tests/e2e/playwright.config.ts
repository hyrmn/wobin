import { defineConfig } from "@playwright/test";

export default defineConfig({
  testDir: ".", // relative to this config file (tests/e2e)
  // Serial execution: every spec shares one SQLite database
  // (/tmp/wobin-e2e.db), and specs seed/assert against specific dates.
  workers: 1,
  use: {
    trace: "retain-on-failure",
    baseURL: process.env.WOBIN_E2E_URL ?? "http://127.0.0.1:8080",
  },
  projects: [
    {
      name: "mobile",
      use: { viewport: { width: 390, height: 844 } },
    },
    {
      name: "desktop",
      use: { viewport: { width: 1280, height: 800 } },
    },
  ],
  webServer: [
    {
      command: "cd ../.. && go run ./cmd/wobin-server",
      url: "http://127.0.0.1:8080/healthz",
      reuseExistingServer: !process.env.CI,
      env: {
        WOBIN_ADDR: "127.0.0.1:8080",
        WOBIN_DB_PATH: "/tmp/wobin-e2e.db",
        WOBIN_DEV_AUTH_BYPASS: "true",
        WOBIN_COOKIE_SECURE: "false",
        WOBIN_REGISTRATION: "true",
      },
    },
    {
      // Second instance WITHOUT the dev auth bypass, so auth.spec.ts can
      // exercise register/login/logout against real sessions and the
      // requireUser redirect. Shares the same database file.
      command: "cd ../.. && go run ./cmd/wobin-server",
      url: "http://127.0.0.1:8081/healthz",
      reuseExistingServer: !process.env.CI,
      env: {
        WOBIN_ADDR: "127.0.0.1:8081",
        WOBIN_DB_PATH: "/tmp/wobin-e2e.db",
        WOBIN_COOKIE_SECURE: "false",
        WOBIN_REGISTRATION: "true",
      },
    },
  ],
});
