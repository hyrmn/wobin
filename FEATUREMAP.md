# Feature Map

Where every feature lives. For agents and humans: find the page, then the
template and handler. The API contract is `docs/api.md`; design rules are
`docs/design.md`; rationale is `docs/decisions.md`.

## Public pages (no login required)

| Route | Method | Purpose | Template / handler |
|---|---|---|---|
| `/login` | GET, POST | Sign in. POST checks bcrypt credentials, throttles 5 failures / 10 min per IP+email, rotates the session token on success. Shows the "Create one" link only while signup is open. | `templates/login.html` · `auth.go: postLogin` |
| `/register` | GET, POST | Create an account. **404 unless `WOBIN_REGISTRATION=true`** (closed by default). Password 8–72 chars, per-IP limit 10 sign-ups/hour, auto-login on success. | `templates/register.html` · `auth.go: postRegister` |
| `/logout` | POST | Destroy the session, redirect to `/login`. | form in `templates/base.html` · `auth.go: postLogout` |
| `/healthz` | GET | Liveness probe; body `ok`. | `server.go` |
| `/assets/…` | GET | Static CSS/JS/fonts/icons. Directory listings 404. | embedded `web/assets` |

## Logged-in pages (session required; unauthenticated → 302 `/login`)

| Route | Method | Purpose | Template / handler |
|---|---|---|---|
| `/` | GET | Month calendar (Monday-first grid). Click a day to open the status picker (Home/Office/Vacation/Sick); tapping a marked day then **Clear** deselects it. `?month=YYYY-MM` navigates. | `templates/calendar.html` · `web.go: pageCalendar` |
| `/days` | POST | htmx partial: set or clear ONE day (`date`, `status`; empty status clears). Responds with the re-rendered month grid. | `web.go: postDays` |
| `/bulk` | GET | Bulk editor: date-range rows and CSV import for back-filling many days at once. | `templates/bulk.html` · `web.go: pageBulk` |
| `/bulk/ranges` | POST | htmx partial: apply range rows (`from-N`, `to-N`, `status-N`, `weekends-N`). Weekends skipped unless checked; rows must be contiguous; max 200 ranges / 10,000 days. | `web.go: postBulkRanges` |
| `/bulk/csv` | POST | htmx partial: multipart CSV import (`date,status`; header, blank lines and `#` comments allowed; 2 MiB body cap; every bad row reported, all-or-nothing apply). | `web.go: postBulkCSV` · `bulk.go: parseBulkCSV` |
| `/bulk/template.csv` | GET | Download the CSV template (`date,status` header + today). | `web.go: serveTemplateCSV` |
| `/settings` | GET | Personal access tokens: create (secret revealed **exactly once**), two-step revoke, list with last-used. | `templates/settings.html` · `web.go: pageSettings` |
| `/settings/tokens` | POST | htmx partial: mint a `wob_…` PAT (sha256 at rest) and reveal it once in a dialog. Disabled under dev auth bypass. | `web.go: postTokenCreate` |
| `/settings/tokens/revoke` | POST | htmx partial: revoke one token (user-scoped), refresh the list. | `web.go: postTokenRevoke` |
| `/report` | GET | Year report: 12 month rows × status counts for tax filing. `?year=YYYY`. | `templates/report.html` · `web.go: pageReport` |
| `/report.csv` | GET | Same year as a CSV download with a Total row. | `web.go: reportCSV` |

## Client API (Bearer PAT — no cookies, no CSRF)

| Route | Method | Purpose |
|---|---|---|
| `/api/v1/me` | GET | Token owner's identity. |
| `/api/v1/days/{date}` | PUT | Set one day's status (`{"status":"home|office|vacation|sick"}`); overwrite semantics. |
| `/api/v1/days/{date}` | DELETE | Clear one day; idempotent (always 204). |
| `/api/v1/days` | GET | List days in `[from,to]` (both required, max 366-day span). |
| `/api/v1/days/bulk` | POST | Apply explicit days and/or ranges atomically (same rules as `/bulk`). |

Errors are JSON: `{"error":{"code":"validation|auth|not_found|internal","message":"…"}}`.
Clients: `cmd/wobin` (Go CLI), `clients/dotnet` (C# CLI). Mint keys via `/settings`.
