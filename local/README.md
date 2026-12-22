# Local eval control plane

Files-only Docker Compose stack for a local Nuon control plane (Postgres, ClickHouse, Temporal, `ctl-api`, `dashboard-ui`, fake OIDC, embedded registry, and the `:8100` proxy). No CLI binary — config is `.env.defaults` plus a gitignored `.env.local`.

Compose project name: `nuon-local` (OrbStack container group). This is **not** a root-level `compose.yaml`; keep repo-root free for a future full local/dev compose (see mono/nuonctl).

Images float on public ECR `:main` (`public.ecr.aws/p7e3r5y0/...`). Promoted/semver pins are a later phase.

## Files

| File | Role |
| --- | --- |
| `compose.yaml` | Service graph; loads `.env.defaults`, then `.env.local` |
| `.env.defaults` | Shareable local-eval defaults (DB, middleware, fake OIDC, fixed session key + registry token, local storage, localhost URLs, empty GitHub App) |
| `.env.local.example` | Template for `.env.local` — copy on first setup; edit for phone-home URLs / GitHub App / image overrides |

Auth session key, OIDC client secret, and embedded registry token are fixed in `.env.defaults` for local eval (not rotated per machine). Do not reuse them outside this stack.

## Prerequisites

1. **Docker Compose** (OrbStack or Docker Desktop). Services are `linux/amd64`; on Apple Silicon that means emulation/Rosetta.
2. **`.env.local`** — create from the example (gitignored; later `--env-file` wins per key):
   ```bash
   cd local
   cp .env.local.example .env.local
   ```
   Leave it mostly commented for local-only use. Uncomment keys for phone-home URLs, a GitHub App, or image overrides. Compose loads `.env.local` with `required: false`, but every command below passes `--env-file .env.local`, so the file must exist.
3. **Phone-home / public URLs** (only if cloud installs must reach your laptop) — see [Tailscale Funnel setup](#tailscale-funnel-setup).
4. **Optional GitHub App** — private repos only; set both `GITHUB_APP_ID` and `GITHUB_APP_KEY` in `.env.local` (together, or leave empty).

## Bring-up

```bash
cd local
cp .env.local.example .env.local   # first time only

docker compose -p nuon-local -f compose.yaml \
  --env-file .env.defaults \
  --env-file .env.local \
  up -d
```

The first run builds the local `oidc` image (a minute or two). Then confirm startup succeeded:

```bash
docker compose -p nuon-local -f compose.yaml \
  --env-file .env.defaults \
  --env-file .env.local \
  ps
```

Expect `ctl-api-startup` **Exited (0)** and `ctl-api`, `dashboard-ui`, `proxy`, `clickhouse`, and `postgres` **Up**. Open `http://localhost:4000`.

The `proxy` service (`http://localhost:8100`) is part of the default stack: it fronts public API, runner/phone-home, and the embedded registry for tunnels (Funnel/ngrok). Keep it running even for local-only eval so the Funnel path stays ready.

After changing `.env.local` (Funnel URLs, GitHub App, image overrides), recreate the API path and proxy:

```bash
docker compose -p nuon-local -f compose.yaml \
  --env-file .env.defaults \
  --env-file .env.local \
  up -d --force-recreate ctl-api-startup ctl-api ctl-api-worker registry dashboard-ui proxy
```

## Logging in

Open `http://localhost:4000`. You are redirected through the auth service (`http://localhost:8084`) to the fake OIDC login (`http://oidc.localtest.me:5556/default`). Use any email on an allowed domain (`nuon.co`, `example.com`, or `local.test` by default).

## Endpoints

| Service | URL |
| --- | --- |
| Dashboard | `http://localhost:4000` |
| Public API | `http://localhost:8081` |
| Admin / Internal API | `http://localhost:8082` |
| Runner API | `http://localhost:8083` |
| Auth Service | `http://localhost:8084` |
| Local Fake OIDC | `http://oidc.localtest.me:5556/default` |
| Temporal UI | `http://localhost:8233` |
| Proxy (tunnel target) | `http://localhost:8100` |
| Embedded registry | `http://localhost:8094` |

## Tailscale Funnel setup

Cloud installs need a public HTTPS address for your laptop (phone-home + image pulls). The hostname is automatic (`<machine>.<tailnet>.ts.net`); enabling Funnel is not. Local-only dashboard/API work does **not** need Funnel, but still uses the compose `proxy` on `:8100` when you turn Funnel on.

### Preferred: one Funnel to the proxy (`:8100`)

| Path | Goes to |
| --- | --- |
| `/api` | Public API (`:8081`) |
| `/runner` | Runner API / phone-home (`:8083`) |
| `/v2` | Embedded registry (`:8094`) |

```bash
tailscale funnel --bg 8100
tailscale funnel status
```

Put the Funnel host into `.env.local`, then recreate with the command in [Bring-up](#bring-up):

```bash
PUBLIC_API_URL=https://<machine>.<tailnet>.ts.net/api
RUNNER_API_URL=https://<machine>.<tailnet>.ts.net/runner
STACK_API_URL=https://<machine>.<tailnet>.ts.net/runner
EMBEDDED_REGISTRY_URL=https://<machine>.<tailnet>.ts.net
```

### Alternative: path handlers

```bash
tailscale funnel --bg --set-path=/api    http://localhost:8081
tailscale funnel --bg --set-path=/runner http://localhost:8083
tailscale funnel --bg --set-path=/v2     http://localhost:8094/v2
```

### Other tunnels

Forward HTTPS to `localhost:8100` (e.g. ngrok) and set the same four URL keys. Free ngrok has a monthly transfer cap.

```bash
tailscale funnel reset   # stop Funnel
```

## Storage

Images and blobs stay in local Docker volumes (`registry`, `blobs`). No AWS account, S3, or ECR is required. `.env.defaults` sets `COMPOSE_PROFILES=embedded-registry` so the registry service starts with a normal `up -d`.

## Known limitations (WIP)

- **GitHub App**: empty credentials are enough for public-repo / local-only flows; private repos need a real App in `.env.local`.
- **No Funnel auto-detect** — set phone-home URLs in `.env.local` yourself.
