#!/usr/bin/env bash

set -e
set -o pipefail
set -u

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
REPO_DIR="$(cd "${SCRIPT_DIR}/../.." && pwd)"
SWAGGER_FILE="${SCRIPT_DIR}/../../services/ctl-api/docs/public/swagger.json"
STAMP_FILE="${SCRIPT_DIR}/.swagger.stamp"
MODEL_SHARDS="${NUON_SDK_MODEL_SHARDS:-2}"

if [ ! -f "$SWAGGER_FILE" ]; then
  echo >&2 "swagger.json not found at $SWAGGER_FILE"
  echo >&2 "attempting to generate specs via services/ctl-api/cmd/gen"
  (cd "$REPO_DIR/services/ctl-api" && go run cmd/gen/main.go --targets sdk)
fi

if [ ! -f "$SWAGGER_FILE" ]; then
  echo >&2 "swagger.json still missing after generation attempt"
  exit 1
fi

normalized_dir="$(mktemp -d "${TMPDIR:-/tmp}/nuon-sdk-swagger.XXXXXX")"
trap 'rm -rf "$normalized_dir"' EXIT
normalized_spec="$normalized_dir/swagger.json"
# A single-reference allOf otherwise becomes an anonymous struct instead of RolesKey.
jq -f "$REPO_DIR/sdks/sort-enums.jq" "$SWAGGER_FILE" |
  jq '(.definitions["app.RoleDefinition"], .definitions["authz.RoleDefinitionView"])
      .properties.system_key |= if .allOf == [{"$ref": "#/definitions/roles.Key"}]
      then {"$ref": "#/definitions/roles.Key"} else . end' > "$normalized_spec"

swagger_hash="$(shasum -a 256 "$normalized_spec" | awk '{print $1}')"
previous_hash=""
if [ -f "$STAMP_FILE" ]; then
  previous_hash="$(cat "$STAMP_FILE")"
fi

if [ "$swagger_hash" != "$previous_hash" ]; then
  echo >&2 "generating with OAPI spec from $SWAGGER_FILE"

  definitions=()
  while IFS= read -r definition; do
    definitions+=("$definition")
  done < <(jq -r '.definitions | keys[]' "$normalized_spec" | sort)

  shard_pids=()
  for ((shard = 0; shard < MODEL_SHARDS; shard++)); do
    model_args=()
    for ((i = shard; i < ${#definitions[@]}; i += MODEL_SHARDS)); do
      model_args+=(-M "${definitions[$i]}")
    done
    go run github.com/go-swagger/go-swagger/cmd/swagger@v0.33.1 \
      generate \
      model \
      -f "$normalized_spec" \
      "${model_args[@]}" &
    shard_pids+=($!)
  done
  for pid in "${shard_pids[@]}"; do
    wait "$pid"
  done

  go run github.com/go-swagger/go-swagger/cmd/swagger@v0.33.1 \
    generate \
    client \
    --skip-tag-packages \
    --skip-models \
    -f "$normalized_spec"
  echo "$swagger_hash" > "$STAMP_FILE"
else
  echo >&2 "swagger spec unchanged, skipping client generation"
fi

echo >&2 "generating mocks"
go run github.com/golang/mock/mockgen \
  -destination=mock.go \
  -source=client.go \
  -package=nuon
