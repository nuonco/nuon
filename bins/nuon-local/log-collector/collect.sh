#!/bin/sh
set -eu

LOG_DIR="${LOG_DIR:-/logs}"
PROJECT="${COMPOSE_PROJECT:-nuon-local}"
POLL_INTERVAL="${POLL_INTERVAL:-2}"

mkdir -p "$LOG_DIR"

PID_DIR="/tmp/log-collector-pids"
SEEN_DIR="/tmp/log-collector-seen"
rm -rf "$PID_DIR" "$SEEN_DIR"
mkdir -p "$PID_DIR" "$SEEN_DIR"

cleanup() {
  for pidfile in "$PID_DIR"/*; do
    [ -f "$pidfile" ] || continue
    pid=$(cat "$pidfile" 2>/dev/null || true)
    if [ -n "$pid" ]; then
      kill "$pid" 2>/dev/null || true
    fi
  done
  exit 0
}

trap cleanup INT TERM

while true; do
  # Prune exited tailers.
  for pidfile in "$PID_DIR"/*; do
    [ -f "$pidfile" ] || continue
    pid=$(cat "$pidfile" 2>/dev/null || true)
    if [ -z "$pid" ] || ! kill -0 "$pid" 2>/dev/null; then
      rm -f "$pidfile"
    fi
  done

  docker ps -a \
    --filter "label=com.docker.compose.project=${PROJECT}" \
    --format '{{.ID}} {{.State}} {{.Label "com.docker.compose.service"}}' 2>/dev/null | \
  while read -r cid state svc; do
    [ -n "$cid" ] && [ -n "$svc" ] || continue
    [ "$svc" = "log-collector" ] && continue

    pidfile="$PID_DIR/$cid"
    seenfile="$SEEN_DIR/$cid"

    if [ "$state" = "running" ]; then
      if [ -f "$pidfile" ]; then
        continue
      fi
      if [ -f "$seenfile" ]; then
        docker logs -f --timestamps --tail 0 "$cid" >> "$LOG_DIR/${svc}.log" 2>&1 &
      else
        docker logs -f --timestamps "$cid" >> "$LOG_DIR/${svc}.log" 2>&1 &
        touch "$seenfile"
      fi
      echo "$!" > "$pidfile"
    else
      if [ ! -f "$seenfile" ]; then
        docker logs --timestamps "$cid" >> "$LOG_DIR/${svc}.log" 2>&1 || true
        touch "$seenfile"
      fi
    fi
  done

  sleep "$POLL_INTERVAL"
done
