#!/usr/bin/env bash

set -e
set -o pipefail
set -u

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
REPO_DIR="$(cd "${SCRIPT_DIR}/../.." && pwd)"
SWAGGER_FILE="${SCRIPT_DIR}/../../services/ctl-api/docs/runner/runner_swagger.json"
STAMP_FILE="${SCRIPT_DIR}/.swagger.stamp"

if [ ! -f "$SWAGGER_FILE" ]; then
  echo >&2 "runner_swagger.json not found at $SWAGGER_FILE"
  echo >&2 "attempting to generate specs via services/ctl-api/cmd/gen"
  (cd "$REPO_DIR/services/ctl-api" && go run cmd/gen/main.go --targets sdk)
fi

if [ ! -f "$SWAGGER_FILE" ]; then
  echo >&2 "runner_swagger.json still missing after generation attempt"
  exit 1
fi

normalized_dir="$(mktemp -d "${TMPDIR:-/tmp}/nuon-runner-sdk-swagger.XXXXXX")"
trap 'rm -rf "$normalized_dir"' EXIT
normalized_spec="$normalized_dir/runner_swagger.json"
jq -f "$REPO_DIR/sdks/sort-enums.jq" "$SWAGGER_FILE" > "$normalized_spec"

swagger_hash="$(shasum -a 256 "$normalized_spec" | awk '{print $1}')"
previous_hash=""
if [ -f "$STAMP_FILE" ]; then
  previous_hash="$(cat "$STAMP_FILE")"
fi

if [ "$swagger_hash" != "$previous_hash" ]; then
  echo >&2 "generating with OAPI spec from $SWAGGER_FILE"
  rm -rf models/ client/
  go run github.com/go-swagger/go-swagger/cmd/swagger@v0.33.1 \
    generate \
    client \
    --skip-tag-packages \
    -f "$normalized_spec"
  echo "$swagger_hash" > "$STAMP_FILE"
else
  echo >&2 "swagger spec unchanged, skipping client generation"
fi

echo >&2 "generating mocks"
go run github.com/golang/mock/mockgen \
  -destination=mock.go \
  -source=client.go \
  -package=nuonrunner
