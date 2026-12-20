#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/.."
k=(kubectl --context kind-ozerov-hl -n telemetry)
"${k[@]}" create configmap locust-script --from-file=scripts/locustfile.py --dry-run=client -o yaml | "${k[@]}" apply -f -
"${k[@]}" apply -f k8s/locust.yaml
"${k[@]}" wait --for=condition=complete job/locust --timeout=300s || { "${k[@]}" logs job/locust; exit 1; }
"${k[@]}" logs job/locust
