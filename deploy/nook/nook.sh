#!/usr/bin/env bash
# Runs Nook with Docker Compose: deploy/compose.yaml (Nook and Caddy) plus deploy/nook/compose.yaml (Postgres).
#
#   deploy/nook/nook.sh init nook.example.com   # writes deploy/nook/.env with new secrets
#   deploy/nook/nook.sh init --tailscale        # the same for Tailscale Serve, with this machine's tailnet name
#   deploy/nook/nook.sh up                      # builds the image from this checkout and starts everything
#   deploy/nook/nook.sh serve                   # Tailscale only: publishes Nook on https://<machine>.<tailnet>.ts.net
#   deploy/nook/nook.sh setup-url               # the one-time URL that creates the root account
#   deploy/nook/nook.sh backup                  # makes a backup now (while Nook runs)
#   deploy/nook/nook.sh copy-backups <dir>      # copies the backups out of the volume, to move them off the server
#   deploy/nook/nook.sh update                  # after `git pull`: backup, rebuild, restart
#   deploy/nook/nook.sh <compose arguments>     # anything else goes to docker compose, e.g. `logs -f orbit`, `ps`
set -euo pipefail
cd "$(dirname "$0")/../.."

env_file=deploy/nook/.env
compose() {
  local files=(-f deploy/compose.yaml -f deploy/nook/compose.yaml)
  # NOOK_PROXY=tailscale: Tailscale Serve on the host instead of Caddy.
  if [ "$(sed -n 's/^NOOK_PROXY=//p' "$env_file" 2> /dev/null)" = tailscale ]; then
    files+=(-f deploy/nook/compose.tailscale.yaml)
  fi
  docker compose --env-file "$env_file" "${files[@]}" "$@"
}
need_env() {
  [ -f "$env_file" ] || { echo "No $env_file: run $0 init <domain> first." >&2; exit 1; }
}
up() {
  ORBIT_VERSION=$(scripts/version.sh)
  export ORBIT_VERSION
  if [ "${1:-}" = --no-build ]; then
    compose up -d --no-build
  else
    compose up -d --build
  fi
  compose ps
}
tailscale_cli() {
  if command -v tailscale > /dev/null; then
    tailscale "$@"
  else
    /Applications/Tailscale.app/Contents/MacOS/Tailscale "$@"
  fi
}
backup() {
  compose exec orbit /orbit backup create
}

case "${1:-}" in
  init)
    domain=${2:-}
    proxy=caddy
    if [ "$domain" = --tailscale ]; then
      proxy=tailscale
      domain=$(tailscale_cli status --json --peers=false | sed -n 's/^ *"DNSName": "\([^"]*\)\.",*$/\1/p' | head -n 1)
      [ -n "$domain" ] || { echo "Could not read this machine's tailnet name: is Tailscale running?" >&2; exit 1; }
    fi
    [ -n "$domain" ] || { echo "Usage: $0 init <domain> | --tailscale" >&2; exit 1; }
    domain=${domain#https://}
    domain=${domain%/}
    [ ! -f "$env_file" ] || { echo "$env_file exists already: edit it, or move it away first." >&2; exit 1; }
    (
      umask 077
      sed -e "s|^ORBIT_DOMAIN=.*|ORBIT_DOMAIN=$domain|" \
        -e "s|^ORBIT_APP_KEY=.*|ORBIT_APP_KEY=$(openssl rand -base64 32)|" \
        -e "s|^POSTGRES_PASSWORD=.*|POSTGRES_PASSWORD=$(openssl rand -hex 24)|" \
        deploy/nook/.env.example > "$env_file"
      [ "$proxy" = caddy ] || printf '\n# Tailscale Serve on this machine instead of Caddy.\nNOOK_PROXY=tailscale\n' >> "$env_file"
    )
    echo "Wrote $env_file for https://$domain. Keep a copy of ORBIT_APP_KEY and POSTGRES_PASSWORD off this server."
    [ "$proxy" = caddy ] || echo "After \`$0 up\`, run \`$0 serve\` to publish Nook in your tailnet."
    ;;
  up)
    need_env
    up "${2:-}"
    ;;
  setup-url)
    need_env
    url=$(compose logs --no-log-prefix orbit 2>&1 | sed -n 's/^Initial setup URL: //p' | tail -n 1)
    [ -n "$url" ] || { echo "No setup URL in the log: the root account exists, or Nook has not started yet." >&2; exit 1; }
    echo "$url"
    ;;
  serve)
    # Tailscale Serve: HTTPS on the tailnet name, forwarded to Nook's local port.
    need_env
    port=$(sed -n 's/^NOOK_PORT=//p' "$env_file")
    tailscale_cli serve --bg "http://127.0.0.1:${port:-8080}"
    tailscale_cli serve status
    ;;
  backup)
    need_env
    backup
    ;;
  copy-backups)
    need_env
    dir=${2:?Usage: $0 copy-backups <dir>}
    mkdir -p "$dir"
    compose cp orbit:/var/backups/orbit/. "$dir/"
    echo "Copied the backups to $dir."
    ;;
  update)
    need_env
    backup
    up
    ;;
  '' | -h | --help)
    sed -n '2,12p' "$0" | sed 's/^# \{0,1\}//'
    ;;
  *)
    need_env
    ORBIT_VERSION=$(scripts/version.sh) compose "$@"
    ;;
esac
