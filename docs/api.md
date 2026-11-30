# API v1

Base path: `/api/v1`. Authentication: `Authorization: Bearer wob_<token>` on every route. No CSRF (token auth, not cookies). All responses are JSON; errors use:

```json
{"error": {"code": "validation", "message": "human-readable message"}}
```

Error codes are a fixed set:

| Code | HTTP | Meaning |
|---|---|---|
| `validation` | 400 | malformed input (bad date, bad status, bad range) |
| `auth` | 401 | missing or invalid token |
| `not_found` | 404 | unknown route (never "unknown date" — dates are created implicitly) |
| `internal` | 500 | unexpected server error |

## Endpoints

| Method | Path | Body | Semantics |
|---|---|---|---|
| GET | `/api/v1/me` | — | whoami / token check → `{"id":1,"email":"…","name":"…"}` |
| PUT | `/api/v1/days/{date}` | `{"status":"home"}` | upsert; **overwrites on repeat**; 204 on success |
| DELETE | `/api/v1/days/{date}` | — | clear a day; **idempotent — always 204, even if no entry existed** |
| GET | `/api/v1/days?from=YYYY-MM-DD&to=YYYY-MM-DD` | — | list entries `{"days":[{"date":"…","status":"…"}]}` (also powers CLI month/year). **Both `from` and `to` required (400 if missing); span ≤ 366 days.** |
| POST | `/api/v1/days/bulk` | `{"days":[{"date","status"}…], "ranges":[{"from","to","status","includeWeekends"}…]}` | **atomic**: validate everything first; if anything is invalid, 400 validation error whose message lists every problem and NOTHING is written. Otherwise expand ranges, apply in one tx → `{"applied":N,"skipped":M}` |

## Examples

```sh
curl -X PUT "$URL/api/v1/days/2026-11-30" \
     -H "Authorization: Bearer wob_…" -H "Content-Type: application/json" \
     -d '{"status":"home"}'

curl -X POST "$URL/api/v1/days/bulk" \
     -H "Authorization: Bearer wob_…" -H "Content-Type: application/json" \
     -d '{"ranges":[{"from":"2026-12-21","to":"2027-01-06","status":"vacation","includeWeekends":false}]}'
```

## Validation

- Dates: ISO `YYYY-MM-DD`, **real calendar dates** (server parses strictly with `time.Parse("2006-01-02")` and rejects e.g. `2026-02-31`). Date strings are naive — no timezone component.
- Statuses: exactly the four lowercase slugs on the wire. The server is strict; the CLI normalizes before sending.
- Ranges: `from <= to`, span ≤ 366 days, status in the four slugs.
- Bulk: up to 10,000 total days across explicit days and expanded ranges. **`skipped` counts weekends excluded from ranges only — explicit `days` entries are never weekend-skipped.** When an explicit day and a range (or two ranges) cover the same date, **last-in-request wins** (processed in array order).
- A range crossing a year boundary applies to every day inside it (year boundary is not special).
- Email addresses are normalized to lowercase at registration and login.

## Statuses

`home` | `office` | `vacation` | `sick` — exactly these four. Re-submitting a date overwrites it. Public holidays are recorded as `vacation`.

## CSV contract (bulk upload)

Two columns: `date,status` — ISO date, one of the four slugs, one row per day. Template served at `GET /bulk/template.csv` (`text/csv`, attachment). The template contains **no comment lines** — only the header and one example row — so a downloaded, filled-in file always round-trips. Upload via multipart POST `/bulk/csv` (HTML UI); the server validates every row first, reports per-row errors, and applies only when ALL rows are valid.

## Schema (SQLite)

```sql
users(id INTEGER PK, email TEXT UNIQUE, name TEXT, password_hash TEXT, created_at TEXT)
days(user_id INT FK→users, date TEXT 'YYYY-MM-DD', status TEXT CHECK in 4 slugs,
     updated_at TEXT, PRIMARY KEY(user_id, date))
tokens(id INTEGER PK, user_id INT FK→users, name TEXT, token_hash TEXT UNIQUE,
       created_at TEXT, last_used_at TEXT NULL)
sessions(token TEXT PK, data BLOB, expiry REAL)   -- scs session store
```

The PK `(user_id, date)` serves month/year range queries without extra indexes.
