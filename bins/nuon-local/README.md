# nuon-local (Dev Setup)

`nuon-local` runs a local Nuon control plane (Postgres, ClickHouse, Temporal, `ctl-api`, `dashboard-ui`, and a local fake OIDC provider) via Docker Compose in a project named `nuon-local` (shown as the `nuon-local` container group in OrbStack).

Two bring-up paths coexist for now:

| Path | Config | Phone-home / tunnel URLs |
| --- | --- | --- |
| **CLI** (`nuon-local init` / `start`) | Generated `~/.nuon-local/.env` | Auto-detects Tailscale Funnel on first `EnsureEnv`, or `--tunnel-url` / env overrides |
| **Static compose** (files only) | Colocated `.env.defaults` + gitignored `.env.local` | Manual — no Funnel detection; set URLs in `.env.local` (see [Static compose](#static-compose-files-only)) |

This is currently a **dev-only** build. Public ECR publishing and Homebrew packaging are not set up yet.

## Prerequisites

- **OrbStack** (or Docker Desktop with `docker compose`)
- **Go** (matches the repo's Go toolchain) — required for the CLI path (`go run ./bins/nuon-local`); not required for static compose alone
- **Tailscale Funnel** (optional, for cloud installs that phone home): see [Tailscale Funnel setup](#tailscale-funnel-setup)
  - CLI path: if Funnel is already active, `nuon-local init` auto-detects URLs on first run
  - Static path: start Funnel yourself and copy the public URLs into `.env.local` — no auto-detect

## Tailscale Funnel setup

Cloud installs need a public HTTPS address for your laptop (phone-home + image pulls). Tailscale Funnel is the usual option for internal/dev use. The hostname is automatic (`<machine>.<tailnet>.ts.net`); enabling Funnel and the path proxies is not.

Local-only dashboard/API work does **not** need Funnel — skip this section.

### 1. Prerequisites

- [Tailscale](https://tailscale.com/download) installed and logged in (`tailscale status` shows this machine)
- Funnel allowed for the node (Tailscale admin / ACL; first `funnel` command may prompt)
- The nuon-local stack running so targets exist (`proxy` on `:8100`, or API/registry ports below)

### 2. Preferred: one Funnel to the proxy (`:8100`)

The compose `proxy` service path-routes everything runners need:

| Path | Goes to |
| --- | --- |
| `/api` | Public API (`:8081`) |
| `/runner` | Runner API / phone-home (`:8083`) |
| `/v2` | Embedded registry (`:8094`) |

Start Funnel (background) after the stack is up:

```bash
tailscale funnel --bg 8100
```

Confirm:

```bash
tailscale funnel status
# expect something like:
#   https://<machine>.<tailnet>.ts.net (Funnel on)
#   |-- /   proxy http://127.0.0.1:8100
```

Your public host is the HTTPS URL printed there (e.g. `https://rb.tail2117d3.ts.net`). Discover it anytime with:

```bash
tailscale status --json | python3 -c "import sys,json; print(json.load(sys.stdin)['Self']['DNSName'].rstrip('.'))"
# or: tailscale funnel status
```

### 3. Alternative: path handlers to each port

If you already Funnel individual services (or prefer not to use `:8100`), set path proxies instead:

```bash
tailscale funnel --bg --set-path=/api    http://localhost:8081
tailscale funnel --bg --set-path=/runner http://localhost:8083
tailscale funnel --bg --set-path=/v2     http://localhost:8094/v2
```

`tailscale funnel status` should list `/api`, `/runner`, and `/v2` under your Funnel-on host.

### 4. Wire URLs into nuon-local

**Static compose** — no auto-detect. Put the Funnel host into `.env.local` (then recreate ctl-api services):

```bash
# Preferred (:8100 proxy) — use your host from step 2
PUBLIC_API_URL=https://<machine>.<tailnet>.ts.net/api
RUNNER_API_URL=https://<machine>.<tailnet>.ts.net/runner
STACK_API_URL=https://<machine>.<tailnet>.ts.net/runner
EMBEDDED_REGISTRY_URL=https://<machine>.<tailnet>.ts.net
```

For the path-handler layout (step 3), the same URL shape applies: `/api`, `/runner`, and registry at the Funnel host root (registry clients always use `/v2` on that host).

**CLI path** — start Funnel **before** first `init` (or pass the base URL explicitly):

```bash
tailscale funnel --bg 8100
go run ./bins/nuon-local init
# or, any tunnel base:
go run ./bins/nuon-local init --tunnel-url https://<machine>.<tailnet>.ts.net
```

`init` keeps an existing `~/.nuon-local/.env` unless you pass `--force`. To pick up Funnel later without regenerating secrets, edit `PUBLIC_API_URL`, `RUNNER_API_URL`, `STACK_API_URL`, and `EMBEDDED_REGISTRY_URL` in that file and recreate ctl-api.

### 5. Other tunnels (ngrok, etc.)

Forward HTTPS to `localhost:8100`, then use the public base the same way (`--tunnel-url` for CLI, or the four keys in `.env.local` for static). Free ngrok has a monthly transfer cap; image pulls go through the tunnel.

### 6. Stop Funnel

```bash
tailscale funnel reset
# or turn off individual handlers via `tailscale funnel status` / docs for your Tailscale version
```

## Static compose (files only)

Use this when you want Compose + env files without `nuon-local init` / Tailscale detection. Topology matches `compose.yaml`; config is layered via multiple `--env-file` flags (later file wins per key).

### Files

| File | Role |
| --- | --- |
| `compose.static.yaml` | Same stack as `compose.yaml`; services load `.env.defaults`, then optional `.env.local` |
| `.env.defaults` | Shareable local-eval defaults (DB, middleware, fake OIDC, fixed session key + registry token, local storage, localhost URLs, empty GitHub App) |
| `.env.local.example` | Optional per-machine overlays — copy to gitignored `.env.local` when needed |

Auth session key, OIDC client secret, and embedded registry token are fixed in `.env.defaults` for local eval (not rotated per machine). Do not reuse them outside this stack.

### Prerequisites for the static path

1. **Docker Compose** (OrbStack or Docker Desktop).
2. **Optional `.env.local`** — only for overlays (phone-home, temporary image pin, GitHub App). Copy when needed:
   ```bash
   cd bins/nuon-local
   cp .env.local.example .env.local
   ```
   Compose treats `.env.local` as optional (`required: false`). If you pass `--env-file .env.local` on the CLI, the file must exist.
3. **Phone-home / public URLs** (only if cloud installs must reach your laptop) — follow [Tailscale Funnel setup](#tailscale-funnel-setup), then set the four URL keys in `.env.local`. Local-only use can leave them unset (localhost defaults in `.env.defaults`).
4. **Optional GitHub App** — for private repos only, set both `GITHUB_APP_ID` and `GITHUB_APP_KEY` in `.env.local` (both together, or leave empty).
5. **Temporary: pin a local `ctl-api` image** — published `public.ecr.aws/p7e3r5y0/ctl-api:main` does not yet accept empty GitHub App credentials or `BLOB_STORAGE_PROVIDER=filesystem`. Until those ctl-api changes land on `:main` (or a promoted release), build from this tree and point Compose at the local tag:
   ```bash
   # from mono / your usual local build path
   nuonctl builds target ctl-api --target final
   # → tags/pushes locally as dev.nuon.co/ctl-api:final
   ```
   In `.env.local`:
   ```bash
   CTL_API_IMAGE=dev.nuon.co/ctl-api:final
   ```
   Remove this override once `:main` (or your pinned release) includes those changes. Dashboard/runner can stay on the compose `:main` fallbacks unless you need to pin them too.

### Bring-up

From `bins/nuon-local` (add `--env-file .env.local` when that file exists):

```bash
docker compose -p nuon-local -f compose.static.yaml \
  --env-file .env.defaults \
  --env-file .env.local \
  up -d
```

After changing `.env.local` (URLs, GitHub App, `CTL_API_IMAGE`), recreate the ctl-api services so they reload env / pick up a new image:

```bash
docker compose -p nuon-local -f compose.static.yaml \
  --env-file .env.defaults \
  --env-file .env.local \
  up -d --force-recreate ctl-api-startup ctl-api ctl-api-worker registry
```

Do not run the CLI path and the static path against the same ports at once. Prefer one project (`-p nuon-local`) and one compose file per machine.

---

## CLI path (`nuon-local init` / `start`)

### 1. Pick images

`nuon-local` runs the public control-plane images:

- `public.ecr.aws/p7e3r5y0/ctl-api`
- `public.ecr.aws/p7e3r5y0/dashboard-ui`
- `public.ecr.aws/p7e3r5y0/runner`

A dev build (`go run`) uses `:main`, the default in `compose.yaml`. A released `nuon-local` binary pins all three to
its own version. Pin a release yourself with `--image-version <version>` or `NUON_LOCAL_IMAGE_VERSION`, or override any
single image with `--ctl-api-image`, `--dashboard-ui-image`, `--runner-image` or the matching `*_IMAGE` env var.

### 2. Initialize local config

From the repository root:

```bash
go run ./bins/nuon-local init
```

On first run, `nuon-local init` creates `~/.nuon-local/.env` (mode `0600`) with generated local secrets, required `ctl-api` middleware stacks, local storage settings, and Tailscale Funnel URLs if detected. `GITHUB_APP_ID` / `GITHUB_APP_KEY` stay empty unless you supply a real App. Existing `.env` files are preserved on subsequent runs.

If you want to skip Tailscale Funnel detection and keep `http://localhost:8081` / `http://localhost:8083`, pass `--disable-tailscale` (or set `DISABLE_TAILSCALE=true`).

`nuon-local init` does not start Docker containers automatically — it prints next steps (typically `nuon-local start`).

### 3. Start and manage with Docker Compose

From the repository root (or use `go run ./bins/nuon-local start`):

```bash
# Start the stack
docker compose -p nuon-local -f bins/nuon-local/compose.yaml --env-file ~/.nuon-local/.env up -d

# Check status
docker compose -p nuon-local -f bins/nuon-local/compose.yaml --env-file ~/.nuon-local/.env ps

# Tail logs
docker compose -p nuon-local -f bins/nuon-local/compose.yaml --env-file ~/.nuon-local/.env logs -f ctl-api

# Stop containers (keeps volumes/data)
docker compose -p nuon-local -f bins/nuon-local/compose.yaml --env-file ~/.nuon-local/.env stop

# Tear down containers and volumes
docker compose -p nuon-local -f bins/nuon-local/compose.yaml --env-file ~/.nuon-local/.env down -v
```

`ctl-api` can take ~20 seconds after `up -d` before `/livez` responds.

### 4. Logging in

Open `http://localhost:4000`. You will be redirected to the local fake OIDC login page (`http://oidc.localtest.me:5556/default`), which runs as the `oidc` service in `compose.yaml`.

Enter any email address on an allowed domain (`nuon.co`, `example.com`, or `local.test` by default — configurable via `NUON_AUTH_ALLOWED_DOMAINS` in `~/.nuon-local/.env`) and click **Continue**.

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

## State & configuration

Local state lives in `~/.nuon-local/` (override with `--state-dir`):

- `~/.nuon-local/.env` — environment variables passed to compose; safe to edit directly

Service logs are streamed to `/tmp/nuon_local/<service>.log` by the `log-collector` compose service.

### Environment overrides (used when generating `~/.nuon-local/.env`)

- `NUON_LOCAL_GITHUB_APP_KEY` — override the generated throwaway `GITHUB_APP_KEY` PEM (supports literal `\n` escapes)
- `NUON_LOCAL_TUNNEL_URL` — public address of a tunnel to `localhost:8100`; sets the public API, runner API and registry URLs
- `NUON_LOCAL_PHONE_HOME_URL` — override the phone-home base URL (`RUNNER_API_URL` and `STACK_API_URL`), taking precedence over Tailscale Funnel auto-detection
- `NUON_LOCAL_PUBLIC_API_URL` — override `PUBLIC_API_URL`, taking precedence over Tailscale Funnel auto-detection
- `NUON_LOCAL_AWS_ACCOUNT_ID` — AWS account ID for `MANAGEMENT_ACCOUNT_ID` and `MANAGEMENT_ECR_REGISTRY_ID`
- `NUON_LOCAL_AWS_REGION` — AWS region for `AWS_REGION`, `APP_REGION`, `MANAGEMENT_REGION`, `BLOB_STORAGE_REGION`, and the CFN template bucket region
- `NUON_LOCAL_BLOB_STORAGE_BUCKET` — S3 bucket for `BLOB_STORAGE_BUCKET`
- `NUON_LOCAL_CFN_TEMPLATE_BUCKET` — S3 bucket for `AWS_CLOUDFORMATION_STACK_TEMPLATE_BUCKET`
- `NUON_LOCAL_MANAGEMENT_IAM_ROLE_ARN` — IAM role ARN for `MANAGEMENT_IAM_ROLE_ARN` (used by `ctl-api` for ECR repo management and S3 access)

The AWS settings are only needed to [store images and files in AWS](#optional-store-images-and-files-in-aws). Set any of the account, bucket or role values and `init` requires all five. Each one can come from its flag (`--aws-account-id`, `--aws-region`, `--blob-storage-bucket`, `--cfn-template-bucket`, `--management-iam-role-arn`), its `NUON_LOCAL_*` variable, or, with `--from-terraform`, the Terraform outputs. Flags and variables win over Terraform outputs.

## Storage

By default everything is stored in Docker volumes, and no AWS account is needed:

- `registry`: app images, served by the `registry` service on `localhost:8094`
- `blobs`: files `ctl-api` would otherwise keep in S3

Without a CloudFormation template bucket, AWS install stacks have no CloudFormation quick link. Apply them with Terraform instead.

## Installs in a real cloud account

Runners in a cloud account need a public address for your machine. Set up the tunnel first ([Tailscale Funnel setup](#tailscale-funnel-setup)), then point `PUBLIC_API_URL` / `RUNNER_API_URL` / `STACK_API_URL` / `EMBEDDED_REGISTRY_URL` at it (CLI auto-detect or static `.env.local`).

The registry requires a login for every request, and its cleanup port is not exposed. Images are pulled through the tunnel — check transfer limits on free tunnels (e.g. ngrok).

## Optional: store images and files in AWS

To provision S3 buckets and the management IAM role (for per-app ECR repos) in your AWS account:

```bash
cd bins/nuon-local/terraform
terraform init
terraform apply -var="aws_account_id=<12-digit-account-id>" -var="aws_region=<region>"
cd ../../..
go run ./bins/nuon-local init --from-terraform --no-tty
```

Interactive `init` (run in a terminal) asks where to store images and files. Choose S3 and ECR, and it asks for the account ID and region, then offers to run Terraform for you. Use `--no-tty` (or pipe the output) for scripts and agents. `init` does not run Terraform in that mode, so `terraform apply` must already have succeeded.

`init` writes `~/.nuon-local/.env` only when the file is missing. To switch between local and AWS storage, run `down -v` first, then `init --force`: existing apps and files stay where they were created. `--force` also regenerates the database and OIDC secrets, so existing volumes need `down -v` before they work again. `compose.yaml` mounts `~/.aws` read-only and forwards `AWS_PROFILE` / `AWS_ACCESS_KEY_ID` / `AWS_SECRET_ACCESS_KEY` / `AWS_SESSION_TOKEN` into `ctl-api` and `ctl-api-worker`.

## Known limitations (WIP)

- **Runner container**: may still need a pre-seeded runner ID/token for non-sandbox paths; `run-local` is wired for sandbox installs.
- **GitHub App**: empty `GITHUB_APP_ID` / `GITHUB_APP_KEY` are enough for public-repo and local-only flows. Private-repo App integrations need a real App in `.env` / `.env.local` (both set together).
- **Static path**: no Tailscale Funnel auto-detect — set phone-home URLs in `.env.local` when needed (see [Static compose](#static-compose-files-only) and [Tailscale Funnel setup](#tailscale-funnel-setup)).
- **Temporary `CTL_API_IMAGE` pin**: published `:main` still rejects empty GitHub + filesystem blobs. Use a local `dev.nuon.co/ctl-api:final` build (see static-path prereq §5) until those ctl-api changes land; then drop the override.
