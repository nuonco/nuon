# OCI registry

An OCI registry built on `distribution/v3` that stores images in S3. It runs as
its own command and needs no database or Temporal.

It has no auth yet, so don't expose it outside your machine.

| Port | Setting | Purpose |
| --- | --- | --- |
| 8094 | `OCI_REGISTRY_HTTP_PORT` | Push and pull |
| 8095 | `OCI_REGISTRY_INTERNAL_HTTP_PORT` | Cleanup |

## Run locally

Start SeaweedFS from `mono` and create the bucket once:

```sh
docker start seaweedfs
env AWS_ACCESS_KEY_ID=local AWS_SECRET_ACCESS_KEY=local AWS_REGION=us-west-2 aws --endpoint-url http://localhost:8333 s3 mb s3://oci-registry
```

Then, from `services/ctl-api`:

```sh
nuonctl service exec-local ctl-api env AWS_ACCESS_KEY_ID=local AWS_SECRET_ACCESS_KEY=local OCI_REGISTRY_STORAGE_BUCKET=oci-registry OCI_REGISTRY_STORAGE_ENDPOINT=http://localhost:8333 OCI_REGISTRY_STORAGE_FORCE_PATH_STYLE=true go run . api-registry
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
in-flight requests take longer than `OCI_REGISTRY_DRAIN_TIMEOUT` (default 5m),
cleanup gives up and pushes resume.

A push that is partway through when cleanup runs can fail and need a retry.

The pause only covers this one process, so run a single replica.
