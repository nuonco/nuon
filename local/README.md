# Local eval control plane

Files-only Docker Compose stack for a local Nuon control plane (Postgres, ClickHouse, Temporal, `ctl-api`, `dashboard-ui`, fake OIDC, embedded registry). No CLI binary — config is `.env.defaults` plus an optional gitignored `.env.local`.

Compose project name: `nuon-local` (OrbStack container group). This is **not** a root-level `compose.yaml`; keep repo-root free for a future full local/dev compose (see mono/nuonctl).

## Files

| File | Role |
| --- | --- |
| `compose.yaml` | Service graph; loads `.env.defaults`, then optional `.env.local` |
| `.env.defaults` | Shareable local-eval defaults (DB, middleware, fake OIDC, fixed session key + registry token, local storage, localhost URLs, empty GitHub App) |
| `.env.local.example` | Optional per-machine overlays — copy to `.env.local` when needed |

Auth session key, OIDC client secret, and embedded registry token are fixed in `.env.defaults` for local eval (not rotated per machine). Do not reuse them outside this stack.

## Prerequisites

1. **Docker Compose** (OrbStack or Docker Desktop).
2. **Optional `.env.local`** — overlays only (phone-home URLs, temporary image pin, GitHub App):
   ```bash
   cd local
   cp .env.local.example .env.local
   ```
   Compose treats `.env.local` as optional (`required: false`). If you pass `--env-file .env.local` on the CLI, the file must exist.
3. **Phone-home / public URLs** (only if cloud installs must reach your laptop) — see [Tailscale Funnel setup](#tailscale-funnel-setup). Local-only use can leave them unset.
4. **Optional GitHub App** — private repos only; set both `GITHUB_APP_ID` and `GITHUB_APP_KEY` in `.env.local` (together, or leave empty).
5. **Temporary: pin a local `ctl-api` image** — published `public.ecr.aws/p7e3r5y0/ctl-api:main` does not yet accept empty GitHub App credentials or `BLOB_STORAGE_PROVIDER=filesystem`. Until those changes land on `:main`:
   ```bash
   nuonctl builds target ctl-api --target final
   # → local tag dev.nuon.co/ctl-api:final
   ```
   In `.env.local`:
   ```bash
   CTL_API_IMAGE=dev.nuon.co/ctl-api:final
   ```
   Remove the override once `:main` (or a release tag) includes those changes.

## Bring-up

From this directory (omit `--env-file .env.local` if you have no overlays):

```bash
cd local
docker compose -p nuon-local -f compose.yaml \
  --env-file .env.defaults \
  --env-file .env.local \
  up -d
```

After changing `.env.local`, recreate ctl-api services:

```bash
docker compose -p nuon-local -f compose.yaml \
  --env-file .env.defaults \
  --env-file .env.local \
  up -d --force-recreate ctl-api-startup ctl-api ctl-api-worker registry
```

## Logging in

Open `http://localhost:4000`. You are redirected to the fake OIDC login (`http://oidc.localtest.me:5556/default`). Use any email on an allowed domain (`nuon.co`, `example.com`, or `local.test` by default).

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

Cloud installs need a public HTTPS address for your laptop (phone-home + image pulls). The hostname is automatic (`<machine>.<tailnet>.ts.net`); enabling Funnel is not. Local-only dashboard/API work does **not** need Funnel.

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

Put the Funnel host into `.env.local`, then recreate ctl-api:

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

By default everything is in Docker volumes (`registry`, `blobs`); no AWS account is required. Optional AWS (S3/ECR) Terraform lives in `terraform/` — same module shape as the older CLI path.

## Known limitations (WIP)

- **Runner container**: may still need a pre-seeded runner ID/token for non-sandbox paths; `run-local` is wired for sandbox installs.
- **GitHub App**: empty credentials are enough for public-repo / local-only flows; private repos need a real App in `.env.local`.
- **No Funnel auto-detect** — set phone-home URLs in `.env.local` yourself.
- **Temporary `CTL_API_IMAGE` pin** until published `:main` accepts empty GitHub + filesystem blobs.
