#!/usr/bin/env bash
# Keep a stream of GET requests running while HPA removes idle replicas.
set -euo pipefail
cd "$(dirname "$0")/.."
dest="${1:-.tmp/results}"
mkdir -p "$dest"
go build -o "$dest/load" ./cmd/load
"$dest/load" -rps 500 -seconds 105 | tee "$dest/drain-up.txt"
(
  for _ in {1..13}; do
    printf '%s  ' "$(date -u '+%H:%M:%S')"
    kubectl -n telemetry get hpa telemetry --no-headers
    sleep 10
  done
) > "$dest/drain-scaling.txt" &
observer=$!
"$dest/load" -read -rps 200 -seconds 130 | tee "$dest/drain-down.txt"
wait "$observer"
