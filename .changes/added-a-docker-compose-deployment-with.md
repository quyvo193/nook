---
type: maintenance
---
Added a Docker Compose deployment with Postgres, daily backups and a helper script in `deploy/nook`

- `deploy/nook/nook.sh init <domain>` writes the secrets, `up` builds and starts Nook, Postgres and Caddy
- `init --tailscale` and `serve` publish it in a Tailscale network through Tailscale Serve, without a domain or Caddy
