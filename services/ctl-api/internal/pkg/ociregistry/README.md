# OCI registry

An OCI registry built on `distribution/v3`. It runs as its own command and needs
no database or Temporal.

| Port | Setting | Purpose |
| --- | --- | --- |
| 8094 | `EMBEDDED_REGISTRY_HTTP_PORT` | Push and pull |
| 8095 | `EMBEDDED_REGISTRY_INTERNAL_HTTP_PORT` | Cleanup |

## Storage

Set one of these:

- `EMBEDDED_REGISTRY_STORAGE_PATH`: a folder on disk.
- `EMBEDDED_REGISTRY_STORAGE_BUCKET`: an S3 bucket, using the default AWS
  credentials. `EMBEDDED_REGISTRY_STORAGE_ENDPOINT` and
  `EMBEDDED_REGISTRY_STORAGE_FORCE_PATH_STYLE` point it at another S3-compatible
  server.

## Auth

Clients log in with username `nuon` and a signed token as the password. A token
covers one repository, a list of actions and an expiry. The registry and ctl-api
both need the same `EMBEDDED_REGISTRY_TOKEN_SECRET` (at least 32 characters).

The cleanup port has no auth, so keep it private.

## Use it for app images

Set these on every ctl-api process:

- `EMBEDDED_REGISTRY_ENABLED=true`
- `EMBEDDED_REGISTRY_URL`: the address runners reach the registry at, for
  example `https://registry.example.com`. It can share a hostname with other
  services as long as `/v2` on that hostname goes to the registry.
- `EMBEDDED_REGISTRY_INTERNAL_URL`: optional. The address builds in the control
  plane use, if it's different.
- `EMBEDDED_REGISTRY_TOKEN_SECRET`

Apps created after that store their images here. Existing apps keep the registry
they were created with. Deleting an app leaves its images in the registry.

## Run locally

From `services/ctl-api`, storing images in a local folder:

```sh
nuonctl service exec-local ctl-api -- env EMBEDDED_REGISTRY_STORAGE_PATH=/tmp/oci-registry EMBEDDED_REGISTRY_TOKEN_SECRET=local-only-registry-secret-000000000000 go run . api-registry
```

Print a password, then log in with username `nuon` and push:

```sh
nuonctl service exec-local ctl-api -- env EMBEDDED_REGISTRY_TOKEN_SECRET=local-only-registry-secret-000000000000 go run . api-registry token acme/app --actions pull,push,delete
docker login localhost:8094 -u nuon
docker tag alpine:3.20 localhost:8094/acme/app:v1
docker push localhost:8094/acme/app:v1
```

## Delete and clean up

Delete an image by digest, then run cleanup to remove its layers from storage:

```sh
curl -u nuon:<password> -X DELETE localhost:8094/v2/acme/app/manifests/sha256:<digest>
curl -X POST localhost:8095/cleanup
```

Cleanup stops new pushes (they get a 503), waits for in-flight requests to
finish, removes unused layers, then resumes. Pulls keep working throughout. If
in-flight requests take longer than `EMBEDDED_REGISTRY_DRAIN_TIMEOUT` (default 5m),
cleanup gives up and pushes resume.

A push that is partway through when cleanup runs can fail and need a retry.

The pause only covers this one process, so run a single replica.
