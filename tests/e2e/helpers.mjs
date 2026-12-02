// Shared browser context for the agent-browser e2e suite. Every helper is a
// single `agent-browser` CLI call against the shared daemon session; waiting
// assertions poll inside the browser via `wait --fn` so each one is one
// round-trip, giving each one a retry window inside the browser.
import { spawnSync } from "node:child_process";
import { fileURLToPath } from "node:url";
import path from "node:path";

export const SESSION = "wobin-e2e";
export const DEFAULT_TIMEOUT = Number(process.env.WOBIN_E2E_TIMEOUT ?? 5000);

const SHIM_PATH = path.join(
  path.dirname(fileURLToPath(import.meta.url)),
  "clipboard-shim.js",
);

/** Launch a fresh session browser with the clipboard shim registered.
 * Closes any existing browser first: the shim only applies at launch. */
export function launch() {
  ab(["close"]);
  const first = ab(["--init-script", SHIM_PATH, "open", "about:blank"]);
  if (first.code === 0) return;
  // Cold-start race: the very first navigation can miss the load event.
  const retry = ab(["--init-script", SHIM_PATH, "open", "about:blank"]);
  if (retry.code !== 0) {
    throw new Error(`agent-browser launch failed: ${retry.stdout}`);
  }
}
export function ab(args, { json = false } = {}) {
  const argv = ["--session", SESSION, ...(json ? ["--json"] : []), ...args];
  const res = spawnSync("agent-browser", argv, {
    encoding: "utf8",
    env: { ...process.env, AGENT_BROWSER_DEFAULT_TIMEOUT: "15000" },
  });
  const stdout = (res.stdout ?? "").trim();
  let parsed = null;
  if (json && stdout) {
    // The CLI occasionally prints a warning line before the JSON.
    const start = stdout.indexOf("{");
    if (start >= 0) {
      try {
        parsed = JSON.parse(stdout.slice(start));
      } catch {
        parsed = null;
      }
    }
  }
  return {
    code: res.status,
    stdout,
    stderr: (res.stderr ?? "").trim(),
    parsed,
  };
}

export function closeBrowser() {
  ab(["close"]);
}

// --- actions ----------------------------------------------------------------

export function open(url) {
  const first = ab(["open", url]);
  if (first.code === 0) return;
  const retry = ab(["open", url]);
  if (retry.code !== 0) throw new Error(`open ${url} failed: ${retry.stdout}`);
}

export function click(selector) {
  const r = ab(["click", selector]);
  if (r.code !== 0) throw new Error(`click ${selector}: ${r.stderr || r.stdout}`);
}

export function fill(selector, text) {
  const r = ab(["fill", selector, text]);
  if (r.code !== 0) throw new Error(`fill ${selector}: ${r.stderr || r.stdout}`);
}

export function selectByValue(selector, value) {
  const r = ab(["select", selector, value, "--by", "value"]);
  if (r.code !== 0) throw new Error(`select ${selector}: ${r.stderr || r.stdout}`);
}

export function upload(selector, filePath) {
  const r = ab(["upload", selector, filePath]);
  if (r.code !== 0) throw new Error(`upload ${selector}: ${r.stderr || r.stdout}`);
}

export function reload() {
  const r = ab(["reload"]);
  if (r.code !== 0) throw new Error(`reload: ${r.stderr || r.stdout}`);
}

/** Keyboard activation: focus the element, press Enter. For buttons whose
 * click point is covered by fixed chrome (the mobile bottom nav) — a real
 * user path that no coverage check rejects. */
export function activate(selector) {
  const focus = ab(["focus", selector]);
  if (focus.code !== 0) {
    throw new Error(`focus ${selector}: ${focus.stderr || focus.stdout}`);
  }
  const press = ab(["press", "Enter"]);
  if (press.code !== 0) {
    throw new Error(`press Enter on ${selector}: ${press.stderr || press.stdout}`);
  }
}

/** Clear cookies so the next navigation starts logged out (fresh-context
 * semantics: no session carries over between tests). */
export function clearCookies() {
  const r = ab(["cookies", "clear"]);
  if (r.code !== 0) throw new Error(`cookies clear: ${r.stderr || r.stdout}`);
}

export function setViewport(w, h) {
  const r = ab(["set", "viewport", String(w), String(h)]);
  if (r.code !== 0) throw new Error(`set viewport ${w}x${h}: ${r.stderr || r.stdout}`);
}

export function screenshot(filePath) {
  ab(["screenshot", filePath]);
}

export function networkClear() {
  ab(["network", "requests", "--clear"]);
}

/** Tracked requests matching a URL substring, optionally by method. */
export function networkRequests(urlSubstring, method) {
  const args = ["network", "requests", "--json"];
  if (urlSubstring) args.push("--filter", urlSubstring);
  if (method) args.push("--method", method);
  const r = ab(args, { json: true });
  return r.parsed?.data?.requests ?? [];
}

// --- reads ------------------------------------------------------------------

export function getText(selector) {
  // Trust the JSON success flag, not the exit code: the CLI exits nonzero
  // on some responses that carry warnings even when the call succeeded.
  const r = ab(["get", "text", selector], { json: true });
  if (!r.parsed?.success) {
    throw new Error(`get text ${selector}: ${r.stderr || r.stdout}`);
  }
  return r.parsed.data.text ?? "";
}

export function getAttr(selector, attr) {
  const r = ab(["get", "attr", selector, attr], { json: true });
  if (!r.parsed?.success) {
    throw new Error(`get attr ${selector} ${attr}: ${r.stderr || r.stdout}`);
  }
  return r.parsed.data.value ?? "";
}

export function getCount(selector) {
  const r = ab(["get", "count", selector], { json: true });
  if (!r.parsed?.success) {
    throw new Error(`get count ${selector}: ${r.stderr || r.stdout}`);
  }
  return Number(r.parsed.data.count);
}

/** Evaluate JS in the page; returned promises are awaited. */
export function evalJS(script) {
  const r = ab(["eval", script], { json: true });
  if (!r.parsed?.success) {
    throw new Error(`eval: ${r.stderr || r.stdout}`);
  }
  return r.parsed.data.result;
}

export function getStyle(selector, property) {
  const r = ab(["get", "styles", selector], { json: true });
  if (!r.parsed?.success) {
    throw new Error(`get styles ${selector}: ${r.stderr || r.stdout}`);
  }
  return r.parsed.data.styles?.[property] ?? "";
}

// --- waiting assertions -------------------------------------------------------

const q = (sel) => JSON.stringify(sel);
const s = (str) => JSON.stringify(String(str));

async function poll(fn, timeoutMs, label) {
  const deadline = Date.now() + timeoutMs;
  for (;;) {
    const err = fn();
    if (!err) return;
    if (Date.now() > deadline) throw new Error(`${label}: ${err}`);
    await new Promise((r) => setTimeout(r, 250));
  }
}

/** Wait until a JS condition in the page is true (one CLI round-trip). */
export function waitFn(js, timeoutMs = DEFAULT_TIMEOUT) {
  const r = ab(["wait", "--fn", js, "--timeout", String(timeoutMs)]);
  if (r.code !== 0) throw new Error(`wait --fn timed out: ${js}`);
}

// CLI errors sometimes only surface on stderr.
const XPATH_VISIBLE = (xp) =>
  `(() => { const n = document.evaluate(${JSON.stringify(xp)}, document, null, XPathResult.FIRST_ORDERED_NODE_TYPE, null).singleNodeValue; return !!n?.checkVisibility(); })()`;

export function expectVisible(selector, timeoutMs = DEFAULT_TIMEOUT) {
  // `wait --state visible` has no xpath engine; poll XPath in the page.
  if (selector.startsWith("xpath=")) {
    waitFn(XPATH_VISIBLE(selector.slice("xpath=".length)), timeoutMs);
    return;
  }
  const r = ab([
    "wait",
    selector,
    "--state",
    "visible",
    "--timeout",
    String(timeoutMs),
  ]);
  if (r.code !== 0) {
    throw new Error(`expected ${selector} to be visible: ${r.stderr || r.stdout}`);
  }
}

export function expectHidden(selector, timeoutMs = DEFAULT_TIMEOUT) {
  const r = ab([
    "wait",
    selector,
    "--state",
    "hidden",
    "--timeout",
    String(timeoutMs),
  ]);
  if (r.code !== 0) {
    throw new Error(`expected ${selector} to be hidden: ${r.stderr || r.stdout}`);
  }
}

export function expectText(selector, text, timeoutMs = DEFAULT_TIMEOUT) {
  waitFn(
    `document.querySelector(${q(selector)})?.textContent.trim() === ${s(text)}`,
    timeoutMs,
  );
}

export function expectTextContains(selector, text, timeoutMs = DEFAULT_TIMEOUT) {
  waitFn(
    `document.querySelector(${q(selector)})?.textContent.includes(${s(text)})`,
    timeoutMs,
  );
}

/** Assert trimmed text matches a RegExp (Node-side polling; the only user is
 * the token-secret format check, where embedding a regex in the page is not
 * worth the escaping). */
export async function expectTextMatches(
  selector,
  regex,
  timeoutMs = DEFAULT_TIMEOUT,
) {
  await poll(() => {
    let text;
    try {
      text = getText(selector);
    } catch (e) {
      return `${selector} not readable: ${e.message}`;
    }
    return regex.test(text) ? "" : `text ${JSON.stringify(text)} !~ ${regex}`;
  }, timeoutMs, `expected ${selector} to match ${regex}`);
}

export function expectAttr(selector, attr, value, timeoutMs = DEFAULT_TIMEOUT) {
  waitFn(
    `document.querySelector(${q(selector)})?.getAttribute(${s(attr)}) === ${s(value)}`,
    timeoutMs,
  );
}

export async function expectAttrIncludes(
  selector,
  attr,
  value,
  timeoutMs = DEFAULT_TIMEOUT,
) {
  await poll(() => {
    let actual;
    try {
      actual = getAttr(selector, attr);
    } catch (e) {
      return `${selector} not readable: ${e.message}`;
    }
    return actual.includes(value)
      ? ""
      : `attr ${attr}=${JSON.stringify(actual)} lacks ${JSON.stringify(value)}`;
  }, timeoutMs, `expected ${selector} [${attr}] to include ${JSON.stringify(value)}`);
}

/** Assert an attribute does NOT contain a value once the element exists. */
export async function expectAttrNotIncludes(
  selector,
  attr,
  value,
  timeoutMs = DEFAULT_TIMEOUT,
) {
  await poll(() => {
    let actual;
    try {
      actual = getAttr(selector, attr);
    } catch (e) {
      return `${selector} not readable: ${e.message}`;
    }
    return actual.includes(value)
      ? `attr ${attr}=${JSON.stringify(actual)} unexpectedly contains ${JSON.stringify(value)}`
      : "";
  }, timeoutMs, `expected ${selector} [${attr}] to NOT include ${JSON.stringify(value)}`);
}

export async function expectCount(selector, count, timeoutMs = DEFAULT_TIMEOUT) {
  await poll(() => {
    let actual;
    try {
      actual = getCount(selector);
    } catch {
      return "";
    }
    return actual === count
      ? ""
      : `count ${actual} !== ${count}`;
  }, timeoutMs, `expected ${selector} count === ${count}`);
}

export function expectURL(pathname, timeoutMs = DEFAULT_TIMEOUT) {
  waitFn(`location.pathname === ${s(pathname)}`, timeoutMs);
}

export function expectEnabled(selector, enabled, timeoutMs = DEFAULT_TIMEOUT) {
  waitFn(
    `document.querySelector(${q(selector)})?.disabled === ${!enabled}`,
    timeoutMs,
  );
}

export async function expectCss(
  selector,
  property,
  value,
  timeoutMs = DEFAULT_TIMEOUT,
) {
  await poll(() => {
    let actual;
    try {
      actual = getStyle(selector, property);
    } catch (e) {
      return `${selector} not readable: ${e.message}`;
    }
    return actual === value
      ? ""
      : `css ${property}=${JSON.stringify(actual)} !== ${JSON.stringify(value)}`;
  }, timeoutMs, `expected ${selector} ${property} === ${JSON.stringify(value)}`);
}

/** Find by role and act (click/fill/etc.) — the getByRole equivalent. */
export function findRole(role, action, name, value) {
  const args = ["find", "role", role, action];
  if (name) args.push("--name", name);
  if (value !== undefined) args.push(value);
  const r = ab(args);
  if (r.code !== 0) {
    throw new Error(`find role ${role} ${action}: ${r.stderr || r.stdout}`);
  }
}
