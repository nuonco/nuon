# OCI registry

An OCI registry built on `distribution/v3`. It runs as its own command and needs
no database or Temporal.

It has no auth yet, so don't expose it outside your machine.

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

## Run locally

From `services/ctl-api`, storing images in a local folder:

```sh
nuonctl service exec-local ctl-api env EMBEDDED_REGISTRY_STORAGE_PATH=/tmp/oci-registry go run . api-registry
```

Push something:

```sh
docker tag alpine:3.20 localhost:8094/acme/app:v1
docker push localhost:8094/acme/app:v1
```

## Delete and clean up

Delete an image by digest, then run cleanup to remove its layers from storage:

```sh
curl -X DELETE localhost:8094/v2/acme/app/manifests/sha256:<digest>
curl -X POST localhost:8095/cleanup
```

Cleanup stops new pushes (they get a 503), waits for in-flight requests to
finish, removes unused layers, then resumes. Pulls keep working throughout. If
in-flight requests take longer than `EMBEDDED_REGISTRY_DRAIN_TIMEOUT` (default 5m),
cleanup gives up and pushes resume.

A push that is partway through when cleanup runs can fail and need a retry.

The pause only covers this one process, so run a single replica.
