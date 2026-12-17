# Follow-ups

Decisions made during execution without waiting for human input, plus open items. Append new entries under the matching wave section; never edit another wave's entries.

## Wave 1 (scaffold)

- **Migrations live at `internal/server/store/migrations/`** (plan said top-level `migrations/`): go:embed cannot reference parent directories, and the store package owns the schema anyway.
- **Server listens on `:8080`** (`WOBIN_ADDR`), SQLite at `./wobin.db` (`WOBIN_DB_PATH`).
- **`wobin-server` uses env-only config** (no flag parsing beyond subcommand): `serve` (default) and `reset-password` (stub until Wave 2).
- **CSRF keys are generated per boot** (32 random bytes). Cookies/sessions invalidate on restart — acceptable for v1; persist a key file if that ever matters.
- **`WOBIN_DEV_AUTH_BYPASS=true`** logs every request in as a fake user (`dev@wobin.local`) so UI/QA work proceeds before auth lands. Must never be set in production; the security-auditor will double-check it can't leak.
- **SQLite connection pool capped at 1** (`SetMaxOpenConns(1)`) with WAL + 5s busy_timeout to avoid "database is locked".
- **Fonts self-hosted via `@fontsource/poppins` + `@fontsource/plus-jakarta-sans`** (OFL). Fider's brand font (Unigeo 32) is licensed and intentionally not copied.
- **e2e prerequisite**: the suite drives the `agent-browser` CLI — install it once with `npm install -g agent-browser` plus `agent-browser install` (downloads Chrome for Testing to `~/.agent-browser`).
- **.NET: SDK 11.0.100 installed, project targets `net10.0` (LTS).** SDK 11 builds net10.0 via NuGet reference packs — needs network on first restore. If that breaks at work, either target `net11.0` or install SDK 10; CLI code is unaffected.
- **e2e webServer uses `127.0.0.1:8080`** with a `/tmp/wobin-e2e.db` database and the dev auth bypass; `make test-e2e` builds assets first.
- **Go module path is `wobin`** (no domain prefix): private, local-only module.

## Wave 1b (architect review)

The architect persona reviewed the plan + docs before heavy implementation. Disposition of findings:

**Folded in immediately (docs/API/skeleton updated):**
- DELETE `/api/v1/days/{date}` is idempotent **204 always** (a missing entry is not an error).
- `GET /api/v1/days` requires both `from` and `to` (400 otherwise), span ≤ 366 days.
- Bulk is **atomic**: validate everything first; any invalid row → 400 with per-row errors, nothing written. `skipped` counts weekends excluded from ranges only (explicit days are never skipped). Overlapping days: last-in-request wins.
- Fixed error-code enum: `validation` | `auth` | `not_found` | `internal`.
- Strict wire validation: real calendar dates (`time.Parse("2006-01-02")`, rejects `2026-02-31`), exact lowercase status slugs.
- CSV template carries no `#` comment line (guarantees download→fill→upload round-trip).
- `WOBIN_REGISTRATION` defaults to **closed** (`false`); open it explicitly during onboarding.
- Email normalized to lowercase at register and login (SQLite UNIQUE is case-sensitive).
- `make dev` sets `WOBIN_COOKIE_SECURE=false` (Secure cookies are dropped over plain http).
- Timezone: `Europe/Berlin` default via injected `time.Location` + `import _ "time/tzdata"` for the static image.
- Dev bypass hardening: `slog.Warn` at startup; refuse to start when bypass + cookie-secure both on; PAT middleware stays independent of the bypass.

**Deferred (before real user data, after launch):**
- Persist the CSRF key (per-boot keys invalidate open tabs on every deploy while sessions survive).
- Login throttle: trust-proxy handling (XFF only from Caddy), email-primary keying.
- Graceful shutdown (`signal.NotifyContext` + `http.Server.Shutdown`).
- Debounce `last_used_at` writes (~5 min) so API reads don't grow the WAL.

**Ignored (correct as designed):** single module / stdlib mux / single-conn pool + WAL; hard DELETE (no soft deletes); PK `(user_id, date)` as covering index; CSP/HSTS/rate-limit hardening not in v1.

## Wave 2 (frontend)

- **AA green bump:** `--color-status-office` `#16a34a` → `#15803d` (white text on green-600 is 3.3:1; green-700 is 4.9:1, meets AA for the 8px cell labels).
- **`POST /days` carries a hidden `month=YYYY-MM` field** with the visible month so the swapped grid never jumps months; backend honors it.
- **TokenView consumed exactly** as `{ID int64; Name string; CreatedAt string; LastUsedAt *string}`; settings renders `LastUsedAt` as "never" when nil.
- **Token reveal pattern:** `POST /settings/tokens` returns only the `token-reveal` partial; the list refreshes itself via `GET /settings` + `hx-select="#token-list"`.
- **CSRF field fix:** `{{csrfField .Request}}` was embedded inside a `value` attribute in login/register **and** the base.html logout form (rendered an `<input>` inside an attribute). Replaced with the bare template call, which emits the full hidden input.
- **Validation-script recursion fix:** `input.checkValidity()` re-fires the `invalid` event → infinite recursion. Switched to `input.validity.valid` (the modern-web-guidance reference pattern).
- **Small-viewport day labels:** `.day-label` 7.5px / `letter-spacing: 0`, `.day-grid` gap 2px, calendar padding `p-1.5 md:p-3`, 6.5px labels below 380px — VACATION no longer touches cell edges down to 320px.
- **Bulk row guard:** Alpine's `x-on:htmx:configRequest` never fires (namespaced event not parsed); a document-level `htmx:configRequest` listener validates rows and `preventDefault()`s the request, with a `role="alert"` error banner. `required` removed from range-row date inputs.
- **Copy button:** added the `copy-btn` class so the `.copy-btn[data-copied]`/`[data-failed]` state colors actually match.
- **Modern Web Guidance applied:** `dialog` (native showModal, no manual focus trap, overscroll-behavior pair), `copy-button` (live-region bubble outside the button, never disabled, data-copied/data-failed), `accessibility` (outline+offset focus, ≥24px targets, label-for pairing), `validate-input-after-interaction` (`:user-invalid`, `validity.valid`, data-error→aria-describedby only while invalid).

## Wave 2 (backend)

- **Login throttle**: in-memory, key = client IP + lowercased email (source port stripped via `net.SplitHostPort`, X-Forwarded-For honored first). 5 failures within the window → 10-minute lockout; success resets the counter. Per-process only (fine for v1 single instance).
- **Partial data shapes** (frontend templates own the markup; server passes):
  - `bulk-result` (POST /bulk/ranges, /bulk/csv → `#bulk-result`): `{Applied int; Skipped int; Errors []string}` — no days applied when `Errors` is non-empty.
  - `token-list` (GET /settings content + POST /settings/tokens/revoke response): `{Tokens []TokenView}`.
  - `token-reveal` (POST /settings/tokens): `{Name, Token string}`.
  - `TokenView{ID int64; Name, CreatedAt string; LastUsedAt *string}` — `LastUsedAt` nil when never used; templates must nil-check.
  - Server-side fallback partials existed until the frontend's own `token-list`/`token-reveal`/`bulk-result` landed; they're Lookup-guarded and now inert.
- **CSV error format**: `row N: …` where N counts all lines including the header (so the first data row is row 2). Statuses are strict in CSV too (no case normalization).
- **Report month names**: English full names ("January"…"December"); /report.csv adds a final `Total` row.
- **Registration defaults to CLOSED** (`WOBIN_REGISTRATION` unset = closed; set `true` to open during onboarding).
- **Timezone**: `Config.Location` (default Europe/Berlin, `WOBIN_TZ` override, UTC fallback with a warning); used for all date/today/month/year math. `cmd/wobin-server` imports `time/tzdata` so the static binary carries zone data.
- **Dev-bypass refusal rule**: `server.New` refuses to start when `WOBIN_DEV_AUTH_BYPASS` and secure cookies are combined; otherwise logs a loud warning.
- **CSRF + plain HTTP (frontend-reported bug)**: gorilla/csrf v1.7.3 assumes HTTPS unless told otherwise, rejecting plain-HTTP POSTs with Origin ("bad origin") or without Referer. Fixed by marking non-TLS requests `csrf.PlaintextHTTPRequest` — but ONLY when `CookieSecure=false` (dev/local). Production (`CookieSecure=true`) keeps strict HTTPS referer/origin checks.
- **Dev bypass FK (frontend-reported bug)**: the bypass fabricated `user ID 1` without a row, so every POST /days 500'd on the `days.user_id` FK. `store.EnsureDevUser` now INSERT-OR-IGNOREs the dev row at startup when the bypass is on.
- **CSRF token mechanics** (for anyone driving forms without a browser): v1.7.3 masks tokens per request and stores a securecookie-encoded cookie; the only postable value is the one rendered in the page (`<meta name="csrf-token">` in base.html / `csrfField` in forms). The 403 body includes `csrf.FailureReason`.
- **Session**: scs cookie now sets `Path="/"` explicitly; the session stores `*store.User` under `"user"` and requires `gob.Register(&store.User{})` (init in auth.go).
- **reset-password subcommand**: `wobin-server reset-password --email x@example.com`; prompts twice (hidden via x/term, falls back to piped stdin).

## Wave 2b (C# CLI)

- **Solution layout**: `clients/dotnet/Wobin.sln` (classic .sln; `dotnet new sln` on SDK 11 defaults to `.slnx`, created with `--format sln`), projects `Wobin.Cli` and `Wobin.Cli.Tests`, both **net10.0**.
- **net10.0 on SDK 11.0.100 worked as planned**: `Microsoft.NETCore.App.Ref 10.0.15` restored from NuGet at build time. At *run* time the machine only has the .NET 11 shared runtime installed, so both csproj files set `<RollForward>Major</RollForward>` — build/target stay net10.0 (LTS per D-14), local dev launches on the 11 runtime. Installing the .NET 10 runtime would make that line a no-op.
- **Package versions**: `Spectre.Console` 0.57.2 + `Spectre.Console.Cli` 0.57.2 (current stable). `System.Text.Json` (inbox) for all JSON.
- **`CliException` instead of Spectre exception types**: Spectre 0.57.2 removed `CommandException`; the replacements (`CommandRuntimeException` etc.) have ctor surfaces that are internal churn. The CLI defines its own tiny `CliException : Exception`, throws it everywhere for user-facing errors, sets `config.PropagateExceptions()`, and `Program.Main` prints `CliException.Message` to stderr → exit 1 (generic exceptions get `error: <msg>`, also exit 1). No dependency on Spectre internals.
- **Spectre.Cli 0.57 API notes**: `AsyncCommand<T>.ExecuteAsync` now takes a `CancellationToken`; `[CommandOption(..., IsRequired = true)]` is gone — options are required by default unless they have a default value.
- **Config file**: `Environment.GetFolderPath(SpecialFolder.ApplicationData)/wobin/config.json` (i.e. `~/.config/wobin/config.json` on Linux per XDG mapping). `wobin config --url --token` merges with the existing file (partial updates allowed, both must exist the first time). File written with 0600 on Linux/macOS (`File.SetUnixFileMode`), dir 0700. `WOBIN_URL`/`WOBIN_TOKEN` override the file at runtime; missing config → same error text as the Go CLI.
- **CLI-only behavioral nicety (not an API deviation)**: `wobin bulk --file` skips a literal `date,status` header row, so the downloaded `bulk/template.csv` (which has a header) round-trips; the Go CLI would reject that row. Everything else mirrors the Go CLI: per-row errors printed, nothing sent if any row is invalid.
- **Contract deviations: none.** Requests verified byte-identical to the Go client in tests: PUT `/api/v1/days/{date}` with `{"status":…}`; GET `/api/v1/days?from=…&to=…`; POST `/api/v1/days/bulk` with null-omitted `days`/`ranges` (matches Go `omitempty`); error envelope parsed into `ApiException {Code, ApiMessage, StatusCode}`.
- **Tests**: 6 xUnit tests, no live server — a fake `DelegatingHandler` records method/path+query/Bearer/body and returns canned responses. Covers set, month list (from/to), range bulk (ranges array), bulk CSV days (days array), whoami, and a 401 envelope parsing into `ApiException` with `Code == "auth"`.
- **Verification**: `dotnet build` 0 warnings/0 errors, `dotnet test` 6/6 green, `dotnet format --verify-no-changes` clean. Also smoke-tested against a local fake HTTP server: month grid and year table render with Spectre markup/legend.

## Wave 3 (tool-engineer)

- Added `docs/openapi.yaml` from the API handlers, shared JSON structs, docs contract, and API/bulk integration tests; documented all five routes, PAT auth, exact status/error enums, date/range rules, bulk atomicity/cap, and weekend default.
- Verified endpoint outcomes and validation against `api.go`, `bulk.go`, `api_test.go`, and `bulk_test.go`; source model fields and JSON names checked in `internal/client/types.go`.
- Mismatch: `docs/api.md` says bulk failures include “per-row errors”; JSON API implementation joins validation messages into one `error.message` string, not a row-error array. Spec reflects implementation. No other contract mismatch found.

## Wave 3 (qa)

- **e2e suite: 28 test runs, 0 failures** across 20+ full runs, both viewports (mobile 390×844, desktop 1280×800), serial (all specs share `/tmp/wobin-e2e.db`, writes must not interleave; 8080 dev-auth-bypass + `WOBIN_REGISTRATION=true`, 8081 real sessions). Run via `make test-e2e`.
- **Spec inventory**: smoke (unchanged), auth (register/validation/duplicate-email/wrong-password/login/logout/unauth-redirect/viewport chrome), calendar (set→overwrite→clear, toggle-deselect, month nav, persistence, legend counts), bulk (rows add/remove, incomplete-row guard with zero-POST proof, range apply, CSV upload), settings (dialog reveal, copy button `data-copied` + `rgb(21,128,61)` + clipboard `wob_…`, close wipes secret, two-step revoke), report (12 month rows, March counts, client-summed totals, year nav, CSV body).
- **Full regression green**: `go vet`, `go test ./...`, `dotnet test` 6/6, `make assets`.
- **Flake fixed at app level** (settings list-refresh race): the token list was refreshed via `htmx.ajax` immediately after create, which could swap `#token-list` mid-revoke and reset the two-step confirm state; refresh now happens on dialog close (build agent applied; spec hardened to await the swap before interacting).
- **Known low issues**: (1) UI copy doesn't explain that day selection toggles and survives status changes — "tap → Clear → tap same day" deselects; (2) e2e DB accumulates stray token rows from failed runs (reset `/tmp/wobin-e2e.db` to clean).

## Wave 4 (reviews folded in)

Reviewer (diff), ui (design/a11y), and security-auditor findings applied by the build agent:

- **TouchToken debounced** (5 min): API reads no longer grow the WAL on every request (reviewer High).
- **Strict JSON decoding**: `DisallowUnknownFields` + single-value body check on PUT /days and POST /days/bulk (reviewer High).
- **Bulk page "today" + report/calendar contexts** use `cfg.Location`/request context instead of `time.Now()`/`context.Background()` (reviewer High/Medium).
- **CSV template example row** now derives from today instead of a hardcoded date (reviewer Low).
- **Go CLI bulk CSV** now enforces canonical `YYYY-MM-DD` (round-trip check) like the server and the C# CLI (reviewer Low).
- **Calendar a11y/UX**: day cells carry human-readable `aria-label`s; compact labels HOME/OFF/VAC/SICK at readable sizes; `role="status"` announcements on set/clear ("Set 10 June to Home"); **Clear now resets the selection** (the "tap → Clear → tap same day" trap is gone — behavior change, e2e spec updated); help copy mentions the deselect tap; weekend column headers use full grey (65% alpha failed AA on cream).
- **Bulk form**: rows are numbered ("Row N"), status defaults to an explicit "Choose a status…" placeholder (no more silent vacation default), guard flags missing status.
- **Register**: name field now `required`. **Settings dialog**: `h1`→`h2`. **Report table**: `.table-scroll` is keyboard-scrollable (`tabindex`, `role="region"`, label).
- **Deferred (documented)**: report server-side totals + year links (page depends on JS for totals today); CLI fallback-error message unification; pastel empty states; tap-target audit of Clear/generic buttons.
- **CLI timezone decision**: the month-grid weekday math is zone-independent (weekdays of calendar dates are absolute), so no CLI zone changes were made; the server's `WOBIN_TZ` (default Europe/Berlin) governs web "today". Documented, revisit if a CLI user reports off-by-one near midnight.

## Wave 5 (deploy)

- Graceful shutdown added to `wobin-server` (SIGINT/SIGTERM → `http.Server.Shutdown`, 10s timeout) so Docker/systemd restarts never interrupt WAL checkpoints.
- Deploy artifacts: `Dockerfile` (node → golang → distroless nonroot, assets built in-container), `docker-compose.yml` (wobin + Caddy, bind mount `/opt/wobin/data` chowned 65532), `Caddyfile` (TLS + HSTS/nosniff/frame-deny/referrer headers), `deploy/wobin.service` (hardened systemd unit), `deploy/backup.sh` (nightly sqlite `.backup` + retention).
- Not verified here: an actual `docker compose build` (needs Docker; run on the VPS or locally with Docker installed).

## Wave 4b (security audit)

security-auditor findings (third attempt returned the report; first two came back empty). All fixed by the build agent:

- **Bulk DoS** (Medium): oversized requests (≤10,000 explicit days, ≤200 ranges) now rejected before expansion; range expansion breaks early past the day cap; per-item error collection capped at 50.
- **Login lockout bypass** (Medium): throttle now keys on the LAST `X-Forwarded-For` entry (the one Caddy appends — earlier entries are client-controlled); stale throttle states are pruned past 512 entries.
- **CSRF failure reason** (Low): logged server-side, clients get a generic 403.
- **PAT in argv** (Low): both CLIs read the token from stdin when `--token` is omitted; `WOBIN_TOKEN` env still works.
- **Dev-bypass PAT minting** (Low): `POST /settings/tokens` returns 403 while `WOBIN_DEV_AUTH_BYPASS` is on, so bypass sessions can't mint persistent credentials. **Behavior change**: the e2e settings spec now runs on the real-session server (8081) with a fresh registered account.
- **Login timing side-channel** (Low): missing-user path burns a dummy bcrypt compare.

Verified clean by the audit: parameterized SQL everywhere, template auto-escaping, PAT entropy + SHA-256 at rest, session RenewToken/fixation defense, cookie flags, startup guard refusing bypass + secure cookies. Verdict: safe to deploy with the documented compose defaults.

## Wave 3 (qa)

Independent end-to-end verification of the frontend through the real UI (agent-browser, Chrome for Testing). All green at time of writing: 28/28 e2e, `go vet ./...`, `go test ./...`, `dotnet test` 6/6, `make assets`.

### Spec inventory (tests/e2e/)

- `run.mjs` — the runner: builds `wobin-server`, starts **two instances** (8080 with `WOBIN_DEV_AUTH_BYPASS=true` + `WOBIN_REGISTRATION=true`, 8081 **without** the bypass so auth runs against real sessions and the `requireUser` redirect; both share the same SQLite file — WAL + busy_timeout makes this safe), then drives every spec twice, serially (mobile 390×844, desktop 1280×800). Cookies are cleared before each test; failures save a screenshot and the server logs to `test-results/`.
- `helpers.mjs` — one CLI call per action; waiting assertions poll in the page via `wait --fn` (the retrying-expect equivalent).
- `specs/smoke.mjs` — login page heading, month grid renders.
- `specs/auth.mjs` (port 8081, both viewports) — unauth `/` → redirect `/login`; empty submit blocked client-side (`validationMessage`); register success → `/` with Log out; duplicate email → "That email is already registered."; wrong password → inline error, no redirect; correct login → `/`; logout destroys the session (`/` redirects to `/login` again); authenticated chrome adapts to viewport (`nav.mobile-nav` vs `.app-header nav`).
- `specs/calendar.mjs` (both viewports) — set day → status button → `data-status` + `day--office` class + legend count updates; overwrite with second status (selection survives the htmx swap); clear reverts; tap-tap deselects (re-asserts "no day picked" and disabled buttons); prev/next month nav (June↔July 2026, first `data-date` is the 1st); status persists across reload; each test leaves the month clean.
- `specs/bulk.mjs` (both viewports) — add/remove range rows; incomplete-row guard: 3 rows with an empty middle → `[data-bulk-error]` shows "Row 2 is empty. Fill it in or remove it before the row below." and **zero POSTs** (`network requests --filter` count, no result card); removing the empty row unblocks → "Done", "Applied 5 day(s)" (Mon 2–Fri 6 Nov 2026, weekends skipped); CSV upload via a temp file → "Done", "Applied 2 day(s)".
- `specs/settings.mjs` (both viewports) — create → `<dialog>` visible with `wob_…` secret; Copy → `data-copied` attribute, background turns office green `rgb(21, 128, 61)`, "Copied" bubble, the exact token reaches `navigator.clipboard.writeText` (a launch-time init script records it on `window.__e2eClipboard` — headless Chrome cannot grant clipboard permissions from the CLI); "Done, I saved it" closes and wipes the reveal; row appears; two-step revoke: Revoke → Keep cancels, Revoke → "Yes, revoke" removes the row.
- `specs/report.mjs` (both viewports) — seeds Mon 3–Wed 5 Mar 2025 (3 office days) through the real /bulk UI; `/report?year=2025` renders 12 month rows, March = `0,3,0,0`, footer totals = client-side sum of rows (asserted both by sum and absolute); year nav ±1; `Download CSV` link href correct; a fetch from the page (shares session cookies) → 200, `text/csv`, body has header + `March,0,3,0,0` + `Total,0,3,0,0`.

Specs deliberately write to disjoint dates (calendar 2026-06, bulk 2026-11, report 2025-03) so runs are repeatable on the shared DB, including across viewports.

### Runner note

The suite runs via `make test-e2e` → `node tests/e2e/run.mjs`: the runner builds the server binary, spawns both instances (reusing any that are already listening), launches the shared `wobin-e2e` agent-browser session with the clipboard-recording init script, and runs every spec at both viewports serially. Requires the `agent-browser` CLI on PATH.

### Flaky / fixed during verification

- **Fixed (spec):** settings create flow raced the app's background token-list refresh (`htmx.ajax GET /settings` issued inside the reveal's `afterSwap` handler): a late swap of `#token-list` reset the two-step revoke state and stalled the confirm click. The spec no longer serialises on that refresh.
- **Fixed (spec):** after a failed login POST the server re-renders the form with empty fields; the spec refills both fields before the successful retry.
- **Fixed (spec):** `testDir` is relative to the config file, so it must be `.` (not `./tests/e2e`), and webServer `command` runs from the config's directory (hence `cd ../..`).
- **Residual flake (none in final 40 settings-only runs + 3 full-suite runs):** none remaining.

### App issues found (ranked)

1. **Medium — settings token-list refresh occasionally never issues its request.** Trace evidence (captured twice): the create POST succeeds, the reveal dialog opens (so the `afterSwap` handler ran), but no second `GET /settings` appears in the network log — the background refresh that adds the new row to the list silently no-ops. Recoverable by reload (token is created server-side; the secret is shown once regardless). Likely `htmx.ajax` being dropped when called synchronously during the `afterSwap` dispatch; a deferred refresh (e.g. on dialog close, or `setTimeout`/`htmx:afterSettle`) would avoid it. Spec carries a reload fallback and reports rather than masks anything else.
2. **Low — revoke leaves no feedback on failure paths.** If `POST /settings/tokens/revoke` ever fails, the row simply stays; there is no error surface in the token list. Not exercised (no injected failure), noted from code reading.
3. **Low — UI copy on the calendar.** "Tap a day to pick it, then choose where you worked that day" doesn't mention that the selection survives status changes/grid swaps and that re-tapping the same day deselects it, so "tap → Clear → tap same day" deselects instead of re-selecting. Behaviour is consistent, the hint is just incomplete.
4. **Low — failed e2e runs leave residue in `/tmp/wobin-e2e.db`** (a created-but-unrevoked token row, registered auth users on 8081). Specs are written to be leftover-tolerant (unique emails, name-filtered token rows, date-scoped months), but a periodic `rm /tmp/wobin-e2e.db*` keeps runs pristine.

Verification method note: day-tap/Alpine behaviour was additionally reproduced manually in a live browser (clicks work on fresh and swapped grids) before blaming the app; the two real app findings above are backed by traces/network logs, not guesswork.

## Wave 4 (tooling)

- **Migrated the e2e suite from the old browser-test framework to agent-browser** (dependency, config, specs and all tooling references removed). 1:1 port: the same 14 cases × 2 viewports = 28 runs, the same two-server topology, the same per-spec date ownership. Waiting assertions poll inside the page via `agent-browser wait --fn` (one CLI round-trip each, the retrying-expect equivalent); reads use `get text/attr/count/styles` and `eval`; the bulk zero-POST proof uses `network requests --filter`.
- **Headless Chrome cannot grant clipboard permissions from the CLI**, so `tests/e2e/clipboard-shim.js` (registered at launch) records `navigator.clipboard.writeText` on `window.__e2eClipboard` and serves it back from `readText`; the settings spec asserts the exact token reaches the clipboard API.
- **Buttons under the fixed mobile nav** (Remove row) are activated by `focus` + `press Enter` — a real keyboard path — because the CLI rejects pointer clicks on covered elements.
- **The CLI's click returns before a form POST commits**, so any step after a navigation-triggering click waits on the URL first (`expectURL`), matching the old framework's click-awaits-navigation semantics.
- **The CLI exits nonzero on some responses that carry warnings even when the call succeeded**, so JSON helpers trust the response's `success` flag, never the exit code.
- XPath selectors need the `xpath=` prefix for `click`/`get count`, and `wait --state visible` has no XPath engine — `expectVisible` polls via `document.evaluate` for those.
- 28/28 green on consecutive runs against the same `/tmp/wobin-e2e.db`.

## Audit wave (2026-12-17, end-to-end website audit)

### User verification (browser + curl, evidence in test-results/qa-web/)
- Register → API key (one-time reveal, copy feedback) → weekday logging (Mon 14–Fri 18 Dec 2026 via UI, incl. overwrite) → reload persistence → logout/login: ALL PASS.
- API contract verified with the minted PAT: /api/v1/me, PUT/GET/DELETE days, bulk, 401 on bad token, cross-user isolation (no IDOR).

### Fixed during the audit
- **e2e settings race**: two-step revoke clicked "Yes, revoke" before Alpine's batched x-show flush (~100 ms) revealed it — deterministic failure on both viewports. Spec now waits (expectVisible) before the second confirm click. Suite back to 28/28.
- **CSV parser** (bulk.go): FieldsPerRecord=2 aborted on the first wrong-field-count or single-column "#" row and row numbers drifted. Rewritten line-oriented (bufio.Scanner + per-line csv.Reader): comments/blank lines skipped, bad rows reported without aborting, physical line numbers, maxBulkErrors cap, 1 MiB line cap.
- **Upload/range DoS**: postBulkCSV now wraps r.Body in http.MaxBytesReader (2 MiB, "file too large" message); /bulk/ranges rejects gapped row numbering and caps at maxBulkRanges.
- **Passwords > 72 bytes** returned 500 (bcrypt cap); register + reset-password now validate ≤ 72 with a message. Boundary tests at 7/72/73.
- **Timezone**: month params parsed with time.Parse (UTC midnight) shifted the rendered month back a day in zones west of UTC; now ParseInLocation(cfg.Location). Test with America/New_York.
- **API error contract**: unknown routes/methods returned plain-text 404/405; a jsonErrors wrapper now emits {"error":{"code":"not_found"}} per docs/api.md.
- **Login throttle**: X-Forwarded-For only honored with WOBIN_TRUST_PROXY=true (default off; docker-compose sets it behind Caddy). Spoofed-XFF lockout-bypass test added.
- **Sessions**: scs HashTokenInStore=true (hashed at rest). SQLite pragmas moved into the DSN (_pragma=…) so replaced connections keep them.
- **Server lifecycle**: ListenAndServe failures exit 1 (systemd/Docker notice); ReadHeader/Read/Write/Idle timeouts set.
- **Dev bypass**: refuses to start if user ID 1 is a real (non-dev) account.
- **Login page**: "Create one" link hidden when registration is closed (was a 404 link).
- **Assets**: directory listings under /assets/ now 404. Panic logging order swapped so recovered panics still emit their request line. Token timestamps render in the configured location.
- **UX**: token name input clears after the reveal dialog closes.

### Tests added (internal/server/audit_test.go, 17 tests)
Each kills a mutation that survived the pre-audit suite: dev-bypass token minting 403, revoke user-scoping, session renewal on login, strict-JSON unknown fields + trailing content, per-email throttle keys, spoofed/honored XFF, Monday-first grid, 366/367-day and 10 000/10 001-day boundaries, password 7/72/73, invalid email, 12-month report incl. Dec 31, weekend-inclusive HTML range + gap rejection, TouchToken debounce, POST /days bad input, JSON 404/405 envelope, CSV comments/field-counts/row-numbers/error cap, register-link gating.

### Known residual risks (documented, not fixed)
- Registration has no rate limit (bcrypt CPU + account enumeration via duplicate-email message). Acceptable while signup is closed; add a per-IP limiter + generic duplicate message before opening public signup.
- No per-IP aggregate login limit (one IP can spray many emails).
- No CSP header (inline scripts/Alpine attrs would need nonces or externalization first).
- Session idle timeout unset (720 h absolute); reset-password does not revoke sessions/PATs.
- CLI (cmd/wobin) readDaysCSV ignores the template's header row and prompts claim hidden input while echoing — out of website scope, documented deviation.
