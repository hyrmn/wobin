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
