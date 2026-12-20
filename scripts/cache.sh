#!/usr/bin/env bash
# Run after bench.sh while no one writes to stream 0.
set -euo pipefail
cd "$(dirname "$0")/.."
dest="${1:-.tmp/results}"
rate="${RPS:-500}"
mkdir -p "$dest"
go build -o "$dest/load" ./cmd/load
url=http://127.0.0.1:18080/analyze
curl -fsS "$url" > "$dest/summary.json"
curl -fsS "$url?cache=off" | cmp "$dest/summary.json" -
for mode in off on on off; do
  "$dest/load" -read -rps "$rate" -seconds 15 -url "$url?cache=$mode"
done | tee "$dest/cache.txt"
