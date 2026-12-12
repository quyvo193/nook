# Deploy Nook

Nook, Postgres and Caddy (HTTPS) on one server with Docker Compose. `deploy/nook/compose.yaml` adds Postgres and
daily backups to upstream's `deploy/compose.yaml`; `deploy/nook/nook.sh` runs Compose with both files.

## Requirements

- A Linux server with Docker and Docker Compose, 2 GB RAM or more (building the image on the server needs about
  2 GB; with less, build elsewhere, see [Build on another machine](#build-on-another-machine)).
- A domain whose DNS A record points to the server.
- Inbound TCP ports 80 and 443 open. Caddy gets the certificate from Let's Encrypt.
- Free Docker subnet `172.30.0.0/24` (see `deploy/compose.yaml`).

## Install

```sh
git clone https://github.com/quyvo193/nook.git && cd nook
deploy/nook/nook.sh init nook.example.com   # writes deploy/nook/.env with new secrets
deploy/nook/nook.sh up                      # builds the image (some minutes) and starts it
deploy/nook/nook.sh setup-url               # open this URL and create the root account
```

Copy `ORBIT_APP_KEY` and `POSTGRES_PASSWORD` from `deploy/nook/.env` to a password manager. Without the app key, a
restored database cannot read its saved secrets.

The root account is the only one that opens Admin. Check `https://<domain>/health/ready`.

## In your tailnet, without a domain

On a machine in your [Tailscale](https://tailscale.com) network (a Mac mini at home, an office server), Tailscale
Serve gives HTTPS at `https://<machine>.<tailnet>.ts.net` and Caddy does not run. Only devices in your tailnet reach
it; share the machine with others in the Tailscale admin console (**Share**).

```sh
deploy/nook/nook.sh init --tailscale   # the domain is this machine's tailnet name; adds NOOK_PROXY=tailscale
deploy/nook/nook.sh up
deploy/nook/nook.sh serve              # tailscale serve --bg http://127.0.0.1:8080
deploy/nook/nook.sh setup-url
```

The tailnet needs HTTPS certificates (admin console → DNS → HTTPS Certificates); `serve` prints a link when they
are off. Nook listens on `127.0.0.1:8080` (`NOOK_PORT`). The machine must not sleep: on macOS, check
`pmset -g` (`sleep 0`), and let Docker start at login. To move to a server with a domain later, restore a backup
there (both use Postgres) and keep the same `ORBIT_APP_KEY`.

## Members without a mail server

Nook works without SMTP. In **Settings → Members**, enter the email, pick the role and create the link, then send
it through chat. A person who forgot their password gets a link from the root user: **Admin → Users → Manage →
Create password recovery link** (valid 30 minutes). Once SMTP is set in **Admin → System email**, Nook can send both.

## Calls

Chat conversations get calls (huddles: voice, camera, screen sharing) once Nook has a LiveKit server. Audio and
video go between the browsers and LiveKit; Nook only signs the join tokens.

1. Create a project in [LiveKit Cloud](https://cloud.livekit.io) (the free plan is enough for a small team), or run
   your own LiveKit server.
2. In the project's **Settings → API keys**, create a key. Put the URL (`wss://…livekit.cloud`), the key and the
   secret in `deploy/nook/.env` as `ORBIT_LIVEKIT_URL`, `ORBIT_LIVEKIT_API_KEY` and `ORBIT_LIVEKIT_API_SECRET`.
3. In **Settings → Webhooks**, add `https://<your domain>/api/v1/livekit/webhook` with the same key. Without it,
   the list of who is in a call is still correct, but up to a minute late when somebody closes the tab.
4. `deploy/nook/nook.sh up`.

The mobile app shows who is in a call; joining from the app comes later.

## Backups

Nook makes a backup every day (`NOOK_AUTOMATIC_BACKUPS` in `deploy/nook/.env`) in the `orbit-backups` volume.
That volume is on the same disk, so also copy backups off the server:

- Simplest: run `deploy/nook/nook.sh copy-backups /some/dir` from a cron job and sync that folder elsewhere.
- Better: save an S3 bucket in **Admin → Storage** (Cloudflare R2, Backblaze B2, AWS S3) and turn on backups in S3
  (and files in S3). Then a new server can restore everything.

A backup restores only into Postgres, never into SQLite. To restore: `deploy/nook/nook.sh stop orbit`,
`deploy/nook/nook.sh run --rm orbit backup restore <id>`, `deploy/nook/nook.sh start orbit`. List backups with
`deploy/nook/nook.sh exec orbit /orbit backup list`.

## Update

```sh
git pull
deploy/nook/nook.sh update   # backup, rebuild, restart; the migrations run at startup
```

An older image cannot open a database that a newer one migrated: keep the backup that `update` made until the new
version works.

## Build on another machine

On a server with little memory, build the image on your computer and copy it:

```sh
ORBIT_VERSION=$(scripts/version.sh)
docker buildx build --platform linux/amd64 --build-arg ORBIT_VERSION=$ORBIT_VERSION -t nook:local --load .
docker save nook:local | gzip | ssh <server> 'gunzip | docker load'
ssh <server> 'cd nook && deploy/nook/nook.sh up --no-build'
```

Use `linux/arm64` for an ARM server.

## Useful commands

| Command | Does |
|---|---|
| `deploy/nook/nook.sh ps` | Shows the containers. |
| `deploy/nook/nook.sh logs -f orbit` | Shows the log. |
| `deploy/nook/nook.sh exec orbit /orbit config show` | Shows the configuration, secrets hidden. |
| `deploy/nook/nook.sh exec orbit /orbit db` | Opens a SQL shell. Make a backup first. |
| `deploy/nook/nook.sh exec orbit /orbit setup-token rotate` | Makes a new setup URL. |
| `deploy/nook/nook.sh down` | Stops everything; the volumes stay. |

More: [`docs/self-hosting.md`](../../docs/self-hosting.md) and [`docs/operations.md`](../../docs/operations.md).
