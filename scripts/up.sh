#!/usr/bin/env bash
# Run from a fresh checkout. Never use the caller's kubeconfig.
set -euo pipefail
cd "$(dirname "$0")/.."
mkdir -p .tmp
export KUBECONFIG="$PWD/.tmp/kube"
export HELM_CACHE_HOME="$PWD/.tmp/helm/cache" HELM_CONFIG_HOME="$PWD/.tmp/helm/config" HELM_DATA_HOME="$PWD/.tmp/helm/data"
for tool in helm kubectl docker curl kind; do command -v "$tool" >/dev/null; done
if kind get clusters 2>/dev/null | grep -qx ozerov-hl; then
  echo "Cluster ozerov-hl already exists. Check its owner before proceeding." >&2
  exit 1
fi
fetch() { curl --fail --location --silent --show-error --retry 3 "$1" -o ".tmp/$2"; }
fetch https://github.com/kubernetes-sigs/metrics-server/releases/download/v0.8.0/components.yaml metrics.yaml
fetch https://github.com/kubernetes/ingress-nginx/releases/download/helm-chart-4.13.3/ingress-nginx-4.13.3.tgz ingress.tgz
fetch https://charts.bitnami.com/bitnami/redis-20.11.5.tgz redis.tgz
fetch https://github.com/prometheus-community/helm-charts/releases/download/prometheus-27.39.0/prometheus-27.39.0.tgz prometheus.tgz
kind create cluster --name ozerov-hl --config k8s/kind.yaml --image kindest/node:v1.34.0 --kubeconfig "$KUBECONFIG" --wait 120s
kubectl create namespace telemetry
kubectl config set-context --current --namespace=telemetry
kubectl apply -f .tmp/metrics.yaml
kubectl patch -n kube-system deploy metrics-server --type=json --patch-file k8s/metrics-patch.yaml
helm upgrade --install ingress .tmp/ingress.tgz -n telemetry -f k8s/nginx.yaml
helm upgrade --install redis .tmp/redis.tgz -n telemetry -f k8s/redis.yaml
helm upgrade --install prom .tmp/prometheus.tgz -n telemetry -f k8s/prometheus.yaml
kubectl create configmap telemetry-dashboards --from-file=dashboards --dry-run=client -o yaml | kubectl apply -f -
kubectl apply -f k8s/grafana.yaml
docker build -t ozerov-telemetry:v1 .
kind load docker-image --name ozerov-hl ozerov-telemetry:v1
kubectl apply -f k8s/app.yaml
kubectl wait --for=condition=available --timeout=300s deployments --all
kubectl rollout status statefulset/prom-alertmanager --timeout=180s
kubectl rollout status deployment/metrics-server -n kube-system --timeout=180s
kubectl get pods,ingress,hpa
echo 'export KUBECONFIG="$PWD/.tmp/kube"'
