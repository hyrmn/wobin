# Deployment

Target: **Hostinger VPS** (assumption: VPS, not shared hosting — a Go binary cannot run on shared hosting). SQLite lives on a volume; TLS terminates at Caddy.

## Primary: Docker + Caddy

```yaml
# docker-compose.yml (sketch)
services:
  wobin:
    build: .
    restart: unless-stopped
    volumes:
      - wobin-data:/data
    environment:
      WOBIN_DB_PATH: /data/wobin.db
      WOBIN_BASE_URL: https://wobin.example.com
      WOBIN_COOKIE_SECURE: "true"
      WOBIN_REGISTRATION: "closed"   # set after onboarding
  caddy:
    image: caddy:2-alpine
    restart: unless-stopped
    ports: ["80:80", "443:443"]
    volumes:
      - ./Caddyfile:/etc/caddy/Caddyfile
      - caddy-data:/data
volumes:
  wobin-data:
  caddy-data:
```

Caddyfile:

```
wobin.example.com {
    reverse_proxy wobin:8080
}
```

Dockerfile: multi-stage — `node:24-alpine` (npm ci, vendor, Tailwind build) → `golang:1.27-alpine` (CGO_ENABLED=0 build) → `gcr.io/distroless/static` with the binary + embedded assets. SQLite runs fine from a non-root user on a distroless image.

## Alternative: bare binary + systemd

1. `make build` → `bin/wobin-server` (static linux/amd64).
2. Copy to `/opt/wobin/wobin-server`.
3. systemd unit (sketch):

```ini
[Unit]
Description=Wo Bin
After=network.target

[Service]
WorkingDirectory=/opt/wobin
Environment=WOBIN_DB_PATH=/opt/wobin/wobin.db
Environment=WOBIN_BASE_URL=https://wobin.example.com
Environment=WOBIN_COOKIE_SECURE=true
ExecStart=/opt/wobin/wobin-server serve
Restart=on-failure

[Install]
WantedBy=multi-user.target
```

4. Caddy (apt install or docker) reverse-proxies `:8080` with automatic TLS.

## Environment variables

| Var | Default | Purpose |
|---|---|---|
| `WOBIN_ADDR` | `:8080` | listen address |
| `WOBIN_DB_PATH` | `wobin.db` | SQLite file |
| `WOBIN_BASE_URL` | — | external base URL (cookies/links) |
| `WOBIN_REGISTRATION` | `true` | `false`/`closed` disables signup |
| `WOBIN_COOKIE_SECURE` | `true` | `Secure` flag on cookies (turn off only for local dev) |
| `WOBIN_DEV_AUTH_BYPASS` | `false` | dev only — **never set in production** |

## Operations

- **Backups:** nightly `sqlite3 /data/wobin.db ".backup /data/backup-$(date +%F).db"` via cron; keep 14 days.
- **Password reset** (no email in v1): `wobin-server reset-password --email user@example.com` on the box, generates and prints a new password.
- **Upgrades:** `docker compose pull && docker compose up -d`; migrations run automatically at startup (goose).
