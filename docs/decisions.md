# Decisions

Every technology choice for Wo Bin, with the alternative rejected and the trigger to revisit. Updated as decisions change. Sources: `/home/ben/.opencode/plan/wobin-v1-plan.md` (original plan).

- **D-01 Monorepo, single Go module `wobin`.** Server, Go CLI, and shared API client live in one module so integration tests share code with zero cross-module ceremony. Alt: go.work + per-component modules. Revisit if components ever ship independently.
- **D-02 Router: stdlib `http.ServeMux` (Go 1.22+ method/path patterns).** No Chi/Gin: middleware is a few small wrappers, mux patterns cover every route. Revisit if middleware count grows.
- **D-03 SQLite driver: `modernc.org/sqlite` (pure Go, CGO-free).** Alt `mattn/go-sqlite3` needs CGO and complicates cross-compiling to Hostinger. Revisit only on a perf wall (won't happen at this scale).
- **D-04 Migrations: `pressly/goose/v3`, SQL files embedded via `embed.FS`, auto-run at server start.** Alt: hand-rolled runner (more code for the same thing). Files live at `internal/server/store/migrations/` because go:embed cannot reach parent directories.
- **D-05 Auth:** bcrypt passwords; `alexedwards/scs/v2` cookie sessions (HttpOnly, SameSite=Lax, Secure behind TLS); `gorilla/csrf` for all HTML form POSTs (token in `<meta>`, wired into HTMX via `hx-headers`). PATs: 32 random bytes URL-safe, prefix `wob_`, stored SHA-256-hashed, shown ONCE at creation, labeled, revocable, `last_used_at` tracked. In-memory failed-login throttle per IP+email.
- **D-06 Templates: stdlib `html/template` + `embed.FS`.** Alt `templ` (codegen, not worth it at this size). Dev mode (`WOBIN_DEV_TEMPLATES`) swaps embed for `os.DirFS` so templates hot-reload.
- **D-07 Frontend: HTMX (form posts return partials) + Alpine.js (day selection state, dialogs/drawers, bulk-row add/remove, copy-to-clipboard).** htmx, Alpine, and fonts are vendored/self-hosted from npm into `internal/server/web/assets/vendor/` — no CDN (GDPR-friendly, offline-capable).
- **D-08 CSS: Tailwind v4 via `@tailwindcss/cli`, root `package.json`, CSS-first config.** Input `internal/server/web/assets/app.css` → output `assets/app.min.css` (gitignored; built by `make assets` and the Docker stage). Status colors + Fider tokens are `@theme` variables. No `tailwind.config.js`.
- **D-09 Design cues from fider.io** (extracted from their production CSS, Nov 2026 — full token table in `design.md`): cream/white surfaces, ink `#2b2b2b`, primary CTA = yellow `#f7cb45` with 1px black border and dark text, 8px radii, Poppins + Plus Jakarta Sans (Fider's brand font Unigeo 32 is licensed, so we take the vibe, not the font).
- **D-10 Calendar: Monday-first weeks (German convention), weekend columns grey; each day cell exposes `data-date` + `data-status` (the test contract).** Mobile-first: sticky bottom bar with the four state buttons + Clear; tap a day to select, then a state. Status always readable without color (text label + `aria-label`), contrast AA.
- **D-11 Statuses: exactly four slugs (`home`, `office`, `vacation`, `sick`); no holiday status.** Public holidays get recorded as `vacation` via bulk ranges. Weekend skipping: bulk ranges skip Sat/Sun by default; checkbox (UI) / `includeWeekends` (API) opts in.
- **D-12 API v1, JSON, Bearer PAT auth** (contract in `api.md`). `PUT` for per-day upsert because the contract is overwrite-on-repeat.
- **D-13 CSV: two columns `date,status`, ISO dates, one row per day.** Template served at `GET /bulk/template.csv`. Upload is multipart; validate ALL rows, then apply in one transaction; report per-row errors. 10,000-row cap. Alt (ranges in CSV) rejected: harder to fill in Excel; ranges are covered by the bulk screen + API.
- **D-14 C# CLI: .NET 10 (LTS), `Spectre.Console` + `Spectre.Console.Cli`, `System.Text.Json`, `DateOnly`.** Config: JSON in the OS user-config dir + `WOBIN_URL`/`WOBIN_TOKEN` env overrides. Runs via `dotnet run` at work. Commands mirror the Go CLI.
- **D-15 Go CLI: `spf13/cobra`.** Shares `internal/client` with server integration tests. Config JSON at `os.UserConfigDir()/wobin/config.json` + env overrides. Stdlib `text/tabwriter` + minimal ANSI for month output. Pure Go, cross-platform.
- **D-16 Tests: integration-first.** Go: `httptest` against real handlers with real SQLite (temp file DB); suites `auth_test.go`, `web_test.go`, `api_test.go`, `bulk_test.go`, `client_test.go` — extend these, don't add files, for fixes and features. C#: xUnit with a fake `DelegatingHandler` asserting request shape + response parsing. UI: agent-browser e2e (`tests/e2e/run.mjs` drives the agent-browser CLI).
- **D-17 Dates: naive ISO `YYYY-MM-DD` TEXT in SQLite (sortable, no timezone bugs).** "Today" logic uses the server's local timezone (Europe/Berlin in production). No per-user timezones in v1.
- **D-18 Deployment: Docker multi-stage (node → golang → distroless) + docker-compose with Caddy for TLS** (Hostinger VPS supports Docker). Alternative documented: bare binary + systemd + Caddy. SQLite file on a volume; nightly copy is the backup story.
- **D-19 Registration gate: env `WOBIN_REGISTRATION=closed` to shut the door after onboarding.** Password reset: `wobin-server reset-password --email x` run on the box (no email infra in v1).
- **D-20 Marketing site: `site/` placeholder only.** Stack decided when it is built (leaning: static HTML + the same Tailwind pipeline).

## Repository layout

```
wobin/
├── cmd/wobin-server            # web app + API binary
├── cmd/wobin                   # Go CLI binary
├── internal/server/            # handlers, middleware, auth, templates/assets embed
│   ├── store/                  # SQLite schema, migrations, queries
│   └── web/                    # templates/ + assets/ (embedded)
├── internal/client/            # shared API model + Go API client
├── clients/dotnet/             # C# CLI (Wobin.Cli + tests)
├── site/                       # marketing site placeholder (v1: not built)
├── docs/                       # decisions, api, design, deploy, followup
└── tests/e2e/                  # agent-browser e2e runner + specs
```
