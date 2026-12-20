#!/usr/bin/env bash
# Requires the deployment to be running with two idle pods.
set -euo pipefail
cd "$(dirname "$0")/.."
dest="${1:-.tmp/results}"
mkdir -p "$dest"
go build -o "$dest/load" ./cmd/load
url=http://127.0.0.1:18080/analyze
watch_hpa() {
  while :; do
    printf '%s  ' "$(date -u '+%H:%M:%S')"
    kubectl -n telemetry get hpa telemetry --no-headers
    sleep 10
  done
}
watch_hpa > "$dest/scaling.txt" &
monitor=$!
trap 'kill "$monitor" 2>/dev/null || true' EXIT
"$dest/load" -url "$url" -rps 500 -seconds 300 | tee "$dest/500.txt"
"$dest/load" -url "$url" -rps 1000 -seconds 60 | tee "$dest/1000.txt"
"$dest/load" -url "$url" -rps 1100 -seconds 60 | tee "$dest/1100.txt"
kubectl -n telemetry get events --field-selector reason=SuccessfulRescale > "$dest/rescale.txt"
