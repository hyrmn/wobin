// Wo Bin e2e runner: builds wobin-server, starts two instances (8080 with the
// dev auth bypass, 8081 with real sessions; both share /tmp/wobin-e2e.db),
// then drives every spec twice — once at 390x844 (mobile) and once at
// 1280x800 (desktop) — through the agent-browser CLI. Serial, like the old
// suite: specs seed and assert against specific months in one shared DB.
//
// Requires the `agent-browser` CLI on PATH (`npm install -g agent-browser`
// then `agent-browser install` once). Servers already listening are reused.
import { spawn, spawnSync } from "node:child_process";
import { mkdtempSync, mkdirSync, openSync } from "node:fs";
import { tmpdir } from "node:os";
import path from "node:path";
import { fileURLToPath } from "node:url";

import * as h from "./helpers.mjs";

const ROOT = path.resolve(path.dirname(fileURLToPath(import.meta.url)), "../..");
const MAIN_URL = process.env.WOBIN_E2E_URL ?? "http://127.0.0.1:8080";
const AUTH_URL = process.env.WOBIN_E2E_AUTH_URL ?? "http://127.0.0.1:8081";
const DB_PATH = process.env.WOBIN_E2E_DB ?? "/tmp/wobin-e2e.db";

const VIEWPORTS = [
  { name: "mobile", width: 390, height: 844 },
  { name: "desktop", width: 1280, height: 800 },
];

const BIN_DIR = mkdtempSync(path.join(tmpdir(), "wobin-e2e-"));
const BIN = path.join(BIN_DIR, "wobin-e2e-server");
const servers = [];

async function healthy(url) {
  try {
    const res = await fetch(`${url}/healthz`, {
      signal: AbortSignal.timeout(500),
    });
    return res.ok;
  } catch {
    return false;
  }
}

async function waitHealthy(url, proc) {
  const deadline = Date.now() + 30_000;
  while (Date.now() < deadline) {
    if (proc && proc.exitCode !== null) {
      throw new Error(`server on ${url} exited with code ${proc.exitCode}`);
    }
    if (await healthy(url)) return;
    await new Promise((r) => setTimeout(r, 200));
  }
  throw new Error(`server on ${url} never became healthy`);
}

/** Build the binary once and run it directly (not `go run`), so cleanup is a
 * single PID per server. Returns null when the port is already served. */
async function ensureServer(url, addr, extraEnv) {
  if (await healthy(url)) {
    console.log(`  reusing ${url}`);
    return null;
  }
  mkdirSync(path.join(ROOT, "test-results"), { recursive: true });
  const log = openSync(
    path.join(ROOT, "test-results", `server-${addr}.log`),
    "w",
  );
  const proc = spawn(BIN, [], {
    cwd: ROOT,
    env: {
      ...process.env,
      WOBIN_ADDR: addr,
      WOBIN_DB_PATH: DB_PATH,
      WOBIN_COOKIE_SECURE: "false",
      WOBIN_REGISTRATION: "true",
      ...extraEnv,
    },
    stdio: ["ignore", "ignore", log],
  });
  servers.push(proc);
  return proc;
}

const results = [];

async function runTest(spec, test, viewport, base) {
  const label = `${viewport.name} > ${spec.name} > ${test.name}`;
  process.stdout.write(`  ${label} ... `);
  const t = {
    ...h,
    base,
    viewport,
    // The mobile state bar and the desktop state panel render the same
    // markup; pick the container that is visible at this viewport.
    stateSel: viewport.width < 768 ? ".state-bar" : "section.card",
  };
  try {
    await test.fn(t);
    results.push({ label, ok: true });
    console.log("ok");
  } catch (err) {
    results.push({ label, ok: false, error: err.message });
    console.log("FAILED");
    console.log(`      ${err.message.split("\n")[0]}`);
    try {
      const shot = path.join(
        ROOT,
        "test-results",
        `${viewport.name}-${spec.name}-${test.name}.png`,
      );
      mkdirSync(path.dirname(shot), { recursive: true });
      h.screenshot(shot);
      console.log(`      screenshot: ${shot}`);
    } catch {
      /* failure artifacts are best-effort */
    }
  }
}

async function main() {
  console.log("Building wobin-server...");
  const build = spawnSync("go", ["build", "-o", BIN, "./cmd/wobin-server"], {
    cwd: ROOT,
    encoding: "utf8",
  });
  if (build.status !== 0) {
    console.error(build.stderr);
    process.exit(1);
  }

  console.log("Starting servers...");
  const mainProc = await ensureServer(MAIN_URL, "127.0.0.1:8080", {
    WOBIN_DEV_AUTH_BYPASS: "true",
  });
  const authProc = await ensureServer(AUTH_URL, "127.0.0.1:8081", {});
  await waitHealthy(MAIN_URL, mainProc);
  await waitHealthy(AUTH_URL, authProc);

  console.log("Launching browser session...");
  h.launch();

  const specs = [
    (await import("./specs/smoke.mjs")).default,
    (await import("./specs/auth.mjs")).default,
    (await import("./specs/bulk.mjs")).default,
    (await import("./specs/calendar.mjs")).default,
    (await import("./specs/report.mjs")).default,
    (await import("./specs/settings.mjs")).default,
  ];

  try {
    for (const viewport of VIEWPORTS) {
      console.log(`\n${viewport.name} (${viewport.width}x${viewport.height})`);
      h.setViewport(viewport.width, viewport.height);
      for (const spec of specs) {
        const base = spec.base === "auth" ? AUTH_URL : MAIN_URL;
        for (const test of spec.tests) {
          // Every test starts logged out: fresh-context semantics.
          h.clearCookies();
          await runTest(spec, test, viewport, base);
        }
      }
    }
  } finally {
    h.closeBrowser();
    for (const proc of servers) proc.kill("SIGTERM");
  }

  const failed = results.filter((r) => !r.ok);
  console.log(`\n${results.length - failed.length}/${results.length} passed`);
  if (failed.length) {
    console.log("\nFailures:");
    for (const f of failed) console.log(`  ${f.label}\n    ${f.error.split("\n")[0]}`);
    process.exit(1);
  }
}

process.on("SIGINT", () => {
  h.closeBrowser();
  for (const proc of servers) proc.kill("SIGTERM");
  process.exit(130);
});

// A late rejection from a mis-awaited assertion must not kill the run.
process.on("unhandledRejection", (err) => {
  console.error(`unhandled rejection: ${err?.message ?? err}`);
});

main();
