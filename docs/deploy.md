# Deployment

Target: **Hostinger VPS** (assumption: VPS, not shared hosting — a Go binary cannot run on shared hosting). SQLite lives on a bind-mounted host directory; TLS terminates at Caddy. The artifacts live in the repo: `Dockerfile`, `docker-compose.yml`, `Caddyfile`, `deploy/wobin.service`, `deploy/backup.sh`.

## Primary: Docker + Caddy

```sh
# on the VPS, once:
mkdir -p /opt/wobin/data && chown -R 65532:65532 /opt/wobin/data   # 65532 = distroless nonroot
# edit docker-compose.yml (WOBIN_BASE_URL) and Caddyfile (domain), then:
docker compose up -d --build
```

The compose file is the source of truth (see `docker-compose.yml`): wobin runs on the distroless `nonroot` image with `/data` mounted from `/opt/wobin/data` (bind mount + `chown` so a non-root container can write the SQLite file), Caddy terminates TLS with automatic certificates and adds HSTS/nosniff/frame-deny/referrer headers. The server performs graceful shutdown on SIGTERM, so `docker compose up -d` never interrupts a WAL checkpoint.

## Alternative: bare binary + systemd

1. `make build` → `bin/wobin-server` (static linux/amd64, zone data embedded).
2. `useradd --system wobin`, copy to `/opt/wobin/`.
3. Install `deploy/wobin.service` to `/etc/systemd/system/`, fix the domain in `WOBIN_BASE_URL`, `systemctl enable --now wobin`.
4. Caddy (apt or Docker) reverse-proxies `:8080` with automatic TLS (see `Caddyfile`).

The unit runs as an unprivileged `wobin` user with `NoNewPrivileges`/`ProtectSystem=strict`/`ProtectHome`; `ReadWritePaths=/opt/wobin` is the only writable path.

## Environment variables

| Var | Default | Purpose |
|---|---|---|
| `WOBIN_ADDR` | `:8080` | listen address |
| `WOBIN_DB_PATH` | `wobin.db` | SQLite file |
| `WOBIN_BASE_URL` | — | external base URL (cookies/links) |
| `WOBIN_REGISTRATION` | `false` (closed) | set `true` to open signup during onboarding, then close it again |
| `WOBIN_COOKIE_SECURE` | `true` | `Secure` flag on cookies (turn off only for local dev) |
| `WOBIN_DEV_AUTH_BYPASS` | `false` | dev only — **never set in production** |
| `WOBIN_TRUST_PROXY` | `false` | trust `X-Forwarded-For` for login-throttle IPs — set `true` ONLY behind Caddy (docker-compose does); a directly exposed server must leave it off or the throttle is bypassable |

## Operations

- **Backups:** nightly `sqlite3 /data/wobin.db ".backup /data/backup-$(date +%F).db"` via cron; keep 14 days.
- **Password reset** (no email in v1): `wobin-server reset-password --email user@example.com` on the box, generates and prints a new password.
- **Upgrades:** `docker compose pull && docker compose up -d`; migrations run automatically at startup (goose).
