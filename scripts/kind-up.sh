#!/usr/bin/env bash
# Prepares a kind cluster for the release tests: Traefik and Prometheus as the live cluster runs
# them, Argo Rollouts with the live values, and three builds of the app loaded into the node:
#   1.0.0 (blue), 2.0.0 (green) and 3.0.0-faulty (30% of requests fail; nothing in the chart says so).
# Creates the cluster first unless it already exists (in CI, helm/kind-action creates it).
# Needs docker, kind, kubectl, helm and yq.
set -euo pipefail
cd "$(dirname "$0")/.."
# shellcheck source=ci/versions.env
source ci/versions.env

CLUSTER="${CLUSTER:-zdr}"
NS="${NS:-zero-downtime}"
IMAGE="${IMAGE:-ghcr.io/abdulwahabtanveer/zero-downtime-releases}"
SHA="$(git rev-parse --short HEAD 2> /dev/null || echo local)"

# If an install times out, show why instead of only "not ready".
on_exit() {
  local rc=$?
  if ((rc != 0)); then
    set +e
    kubectl get pods -A -o wide
    kubectl get events -A --sort-by=.lastTimestamp | tail -30
    for ns in monitoring traefik "$NS"; do
      kubectl -n "$ns" get pods --no-headers 2> /dev/null | awk '$3 != "Running" {print $1}' | while read -r pod; do
        echo "--- $ns/$pod"
        kubectl -n "$ns" describe pod "$pod" | tail -25
        kubectl -n "$ns" logs "$pod" --all-containers --tail=30
      done
    done
  fi
}
trap on_exit EXIT

if ! kind get clusters | grep -qx "$CLUSTER"; then
  kind create cluster --name "$CLUSTER" --config ci/kind.yaml --wait 120s
fi

echo "==> images"
docker build -q -t "$IMAGE:1.0.0" --build-arg APP_VERSION=1.0.0 --build-arg GIT_SHA="$SHA" .
docker build -q -t "$IMAGE:2.0.0" --build-arg APP_VERSION=2.0.0 --build-arg GIT_SHA="$SHA" .
docker build -q -t "$IMAGE:3.0.0-faulty" --build-arg APP_VERSION=3.0.0-faulty --build-arg GIT_SHA="$SHA" \
  --build-arg FAULT_ERROR_RATE=0.3 .
kind load docker-image --name "$CLUSTER" "$IMAGE:1.0.0" "$IMAGE:2.0.0" "$IMAGE:3.0.0-faulty"

echo "==> traefik $TRAEFIK_CHART"
helm upgrade --install traefik traefik --repo https://traefik.github.io/charts --version "$TRAEFIK_CHART" \
  -n traefik --create-namespace -f ci/traefik-values.yaml --wait --timeout 5m

echo "==> prometheus $PROMETHEUS_CHART"
helm upgrade --install prometheus prometheus --repo https://prometheus-community.github.io/helm-charts \
  --version "$PROMETHEUS_CHART" -n monitoring --create-namespace -f ci/prometheus-values.yaml --wait --timeout 5m

# The same namespace and Pod Security level as the live demo.
kubectl create namespace "$NS" --dry-run=client -o yaml | kubectl apply -f -
kubectl label namespace "$NS" pod-security.kubernetes.io/enforce=restricted --overwrite

rollouts_version="$(yq '.spec.sources[0].targetRevision' live/argocd-apps/argo-rollouts.yaml)"
echo "==> argo-rollouts chart $rollouts_version (namespaced, in $NS)"
helm upgrade --install argo-rollouts argo-rollouts --repo https://argoproj.github.io/argo-helm \
  --version "$rollouts_version" -n "$NS" -f live/argo-rollouts-values.yaml --wait --timeout 5m

kubectl get pods -A
