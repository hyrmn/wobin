import { defineConfig } from "@playwright/test";

export default defineConfig({
  testDir: "./tests/e2e",
  use: {
    baseURL: process.env.WOBIN_E2E_URL ?? "http://127.0.0.1:8080",
  },
  webServer: {
    command: "go run ./cmd/wobin-server",
    url: "http://127.0.0.1:8080/healthz",
    reuseExistingServer: !process.env.CI,
    env: {
      WOBIN_ADDR: "127.0.0.1:8080",
      WOBIN_DB_PATH: "/tmp/wobin-e2e.db",
      WOBIN_DEV_AUTH_BYPASS: "true",
      WOBIN_COOKIE_SECURE: "false",
    },
  },
});
