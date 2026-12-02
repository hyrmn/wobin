# Wo Bin

"Wo Bin" ("where am I?") tracks where you worked on any given day — Home, Office, Vacation, or Sick — so you can report Home-Office days to the German tax office and claim money back.

## Components

| Path | What |
|---|---|
| `cmd/wobin-server` | Go web app + JSON API (SQLite, HTML + HTMX + Alpine, Tailwind) |
| `cmd/wobin` | Go CLI client for the API |
| `clients/dotnet` | C#/.NET CLI client (Spectre.Console) |
| `site/` | Static marketing site — not started (out of scope for v1) |
| `docs/` | Decisions, API contract, design, deployment, follow-ups |

## Quick start (dev)

```sh
npm install          # once
make dev             # assets + server with dev auth bypass on http://localhost:8080
make css-watch       # in a second terminal, rebuild CSS on change
```

## Common targets

```sh
make test            # go vet + Go tests (+ C# tests if dotnet SDK present)
make test-e2e        # build assets, then the e2e suite (needs the agent-browser CLI: npm i -g agent-browser && agent-browser install)
make build           # linux/amd64 static binary at bin/wobin-server
```

## Docs

- `docs/decisions.md` — every tech choice and why
- `docs/api.md` — API v1 contract + schema
- `docs/design.md` — design system and template contract
- `docs/deploy.md` — Hostinger deployment
- `docs/followup.md` — choices made during execution without waiting for review

## License

This project is licensed under the **Unlicense** — a public domain dedication.

See [LICENSE.md](LICENSE.md) for the full text, or visit <https://unlicense.org> for details.

In short: do whatever you want with this code. No attribution required. No warranty provided.
