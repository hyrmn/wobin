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
- **Playwright browsers are not installed yet**: run `npx playwright install chromium` before `make test-e2e`.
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
