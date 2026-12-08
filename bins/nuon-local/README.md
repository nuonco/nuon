# nuon-local (Dev Setup)

`nuon-local` prepares local configuration (`~/.nuon-local/.env`) for running a local Nuon control plane (Postgres, ClickHouse, Temporal, `ctl-api`, `dashboard-ui`, and a local fake OIDC provider) via Docker Compose in a project named `nuon-local` (shown as the `nuon-local` container group in OrbStack).

This is currently a **dev-only** build. Public ECR publishing and Homebrew packaging are not set up yet.

## Prerequisites

- **OrbStack** (or Docker Desktop with `docker compose`)
- **Go** (matches the repo's Go toolchain)
- **Control-plane images** in your local Docker cache (see below)
- **Tailscale Funnel** (optional): if active, `nuon-local init` auto-detects your Funnel URLs for `PUBLIC_API_URL`, `RUNNER_API_URL`, and `STACK_API_URL` on first run

## 1. Get the control-plane images

`nuon-local` does not pull from `nuonctl` automatically. Until public images are published, pull the `main` images from ECR once (e.g. by running `nuonctl dev` and stopping it, or pulling directly after ECR login):

- `431927561584.dkr.ecr.us-west-2.amazonaws.com/mono/ctl-api:main`
- `431927561584.dkr.ecr.us-west-2.amazonaws.com/mono/dashboard-ui:main`
- `public.ecr.aws/p7e3r5y0/runner:main` (public, pulled automatically by compose)

## 2. Initialize local config

From the repository root, run `nuon-local init` with the ECR image refs on your first run so they are written into `~/.nuon-local/.env`:

```bash
go run ./bins/nuon-local init \
  --ctl-api-image 431927561584.dkr.ecr.us-west-2.amazonaws.com/mono/ctl-api:main \
  --dashboard-ui-image 431927561584.dkr.ecr.us-west-2.amazonaws.com/mono/dashboard-ui:main
```

On first run, `nuon-local init` creates `~/.nuon-local/.env` (mode `0600`) with generated local secrets, a throwaway RSA PEM for `GITHUB_APP_KEY`, required `ctl-api` middleware stacks, and Tailscale Funnel URLs if detected. Existing `.env` files are preserved on subsequent runs.

If you want to skip Tailscale Funnel detection and keep `http://localhost:8081` / `http://localhost:8083`, pass `--disable-tailscale` (or set `DISABLE_TAILSCALE=true`).

`nuon-local init` does not start Docker containers automatically — it prints the exact `docker compose` commands to run.

## 3. Start and manage with Docker Compose

From the repository root:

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

## 4. Logging in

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
- `NUON_LOCAL_PHONE_HOME_URL` — override the phone-home base URL (`RUNNER_API_URL` and `STACK_API_URL`), taking precedence over Tailscale Funnel auto-detection
- `NUON_LOCAL_PUBLIC_API_URL` — override `PUBLIC_API_URL`, taking precedence over Tailscale Funnel auto-detection
- `NUON_LOCAL_AWS_ACCOUNT_ID` — AWS account ID for `MANAGEMENT_ACCOUNT_ID` and `MANAGEMENT_ECR_REGISTRY_ID`
- `NUON_LOCAL_AWS_REGION` — AWS region for `AWS_REGION`, `APP_REGION`, `MANAGEMENT_REGION`, `BLOB_STORAGE_REGION`, and the CFN template bucket region
- `NUON_LOCAL_BLOB_STORAGE_BUCKET` — S3 bucket for `BLOB_STORAGE_BUCKET`
- `NUON_LOCAL_CFN_TEMPLATE_BUCKET` — S3 bucket for `AWS_CLOUDFORMATION_STACK_TEMPLATE_BUCKET`
- `NUON_LOCAL_MANAGEMENT_IAM_ROLE_ARN` — IAM role ARN for `MANAGEMENT_IAM_ROLE_ARN` (used by `ctl-api` for ECR repo management and S3 access)

The five AWS settings have **no defaults**. `init` fails with the list of missing values rather than writing placeholder account IDs or buckets. Each one can come from its flag (`--aws-account-id`, `--aws-region`, `--blob-storage-bucket`, `--cfn-template-bucket`, `--management-iam-role-arn`), its `NUON_LOCAL_*` variable, or, with `--from-terraform`, the Terraform outputs. Flags and variables win over Terraform outputs.

## AWS ECR & S3 setup (Terraform)

To provision S3 buckets and the management IAM role (for per-app ECR repos) in your AWS account:

```bash
cd bins/nuon-local/terraform
terraform init
terraform apply -var="aws_account_id=<12-digit-account-id>" -var="aws_region=<region>"
cd ../../..
go run ./bins/nuon-local init --from-terraform --no-tty
```

Interactive `init` (run in a terminal) asks for the account ID and region, then offers to run Terraform for you. Use `--no-tty` (or pipe the output) for scripts and agents. `init` does not run Terraform in that mode, so `terraform apply` must already have succeeded.

`init` writes `~/.nuon-local/.env` only when the file is missing. To change AWS settings, delete the file and run `init` again. `--force` also regenerates the database and OIDC secrets, so existing volumes need `down -v` before they work again. `compose.yaml` mounts `~/.aws` read-only and forwards `AWS_PROFILE` / `AWS_ACCESS_KEY_ID` / `AWS_SECRET_ACCESS_KEY` / `AWS_SESSION_TOKEN` into `ctl-api` and `ctl-api-worker`.

## Known limitations (WIP)

- **Runner container**: currently exits `0` immediately because `compose.yaml` does not yet pass the `run` subcommand or a pre-seeded runner ID/token.
- **Temporal `general` namespace**: `temporalio/auto-setup` only creates the `default` namespace; `ctl-api` will log `Namespace general is not found` until namespace bootstrap is added.
- **GitHub App**: `GITHUB_APP_KEY` is a throwaway RSA key so `ctl-api` boots, which means GitHub App integrations (private repo webhooks/installations) will not work until a real GitHub App key is configured.
