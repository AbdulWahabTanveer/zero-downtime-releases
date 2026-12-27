#!/usr/bin/env bash
# Render every values combination and the third-party charts, check them against their schemas, and
# add up the live memory limits. Needs helm, yq v4 and kubeconform.
set -euo pipefail
cd "$(dirname "$0")/.."
# shellcheck source=ci/versions.env
source ci/versions.env

K8S_VERSION="${K8S_VERSION:-1.35.0}"
BUDGET_MI="${BUDGET_MI:-250}"
OUT="$(mktemp -d)"
trap 'rm -rf "$OUT"' EXIT
CRDS='https://raw.githubusercontent.com/datreeio/CRDs-catalog/main/{{.Group}}/{{.ResourceKind}}_{{.ResourceAPIVersion}}.json'
CHART=charts/beacon

# name|value files and --set flags
combos=(
  "default|"
  "live|-f live/values.yaml"
  "live-faulty|-f live/values.yaml --set fault.errorRate=0.3"
  "ci-canary|-f ci/values-canary.yaml"
  "ci-bluegreen|-f ci/values-blueGreen.yaml"
  "bluegreen-manual|--set strategy=blueGreen --set blueGreen.autoPromotionEnabled=false --set analysis.enabled=false"
)
for combo in "${combos[@]}"; do
  name="${combo%%|*}"
  read -r -a args <<< "${combo#*|}"
  helm lint "$CHART" --strict "${args[@]}" > /dev/null
  helm template beacon "$CHART" -n zero-downtime --kube-version "$K8S_VERSION" "${args[@]}" > "$OUT/beacon-$name.yaml"
  echo "rendered beacon/$name: $(grep -c '^kind:' "$OUT/beacon-$name.yaml") objects"
done

if helm template beacon "$CHART" --set strategy=bluegreen > /dev/null 2>&1; then
  echo "an invalid strategy rendered"; exit 1
fi

rollouts_version="$(yq '.spec.sources[0].targetRevision' live/argocd-apps/argo-rollouts.yaml)"
helm template argo-rollouts argo-rollouts --repo https://argoproj.github.io/argo-helm --version "$rollouts_version" \
  -n zero-downtime --kube-version "$K8S_VERSION" -f live/argo-rollouts-values.yaml > "$OUT/argo-rollouts.yaml"
helm template traefik traefik --repo https://traefik.github.io/charts --version "$TRAEFIK_CHART" \
  -n traefik --kube-version "$K8S_VERSION" -f ci/traefik-values.yaml > "$OUT/traefik.yaml"
helm template prometheus prometheus --repo https://prometheus-community.github.io/helm-charts --version "$PROMETHEUS_CHART" \
  -n monitoring --kube-version "$K8S_VERSION" -f ci/prometheus-values.yaml > "$OUT/prometheus.yaml"
for f in argo-rollouts traefik prometheus; do echo "rendered $f: $(grep -c '^kind:' "$OUT/$f.yaml") objects"; done

if [[ "$(yq 'select(.kind == "ClusterRoleBinding") | .metadata.name' "$OUT/argo-rollouts.yaml" | grep -c .)" != 0 ]]; then
  echo "argo-rollouts renders a ClusterRoleBinding; it should run namespaced"; exit 1
fi
yq -e 'select(.kind == "Role") | .rules[] | select(.apiGroups[] == "traefik.io") | .resources[] | select(. == "traefikservices")' \
  "$OUT/argo-rollouts.yaml" > /dev/null

# Kinds the catalog doesn't have are skipped.
kubeconform -strict -summary -kubernetes-version "$K8S_VERSION" \
  -schema-location default -schema-location "$CRDS" -ignore-missing-schemas \
  "$OUT" live/argocd-apps

# Weights in Git would fight the controller on every sync.
for f in "$OUT"/beacon-*.yaml; do
  if yq -e 'select(.kind == "TraefikService") | .spec.weighted.services[] | has("weight")' "$f" 2> /dev/null | grep -q true; then
    echo "$f: TraefikService sets weights; leave them to Argo Rollouts"; exit 1
  fi
done

# At the peak of a release the old and new pods are all running.
mi() {
  case "$1" in
    *Mi) echo "${1%Mi}" ;;
    *Gi) echo $(( ${1%Gi} * 1024 )) ;;
    *) echo "unsupported memory quantity $1" >&2; exit 1 ;;
  esac
}
live="$OUT/beacon-live.yaml"
replicas="$(yq 'select(.kind == "Rollout") | .spec.replicas' "$live")"
app_req="$(mi "$(yq 'select(.kind == "Rollout") | .spec.template.spec.containers[0].resources.requests.memory' "$live")")"
app_lim="$(mi "$(yq 'select(.kind == "Rollout") | .spec.template.spec.containers[0].resources.limits.memory' "$live")")"
gen_req="$(mi "$(yq 'select(.kind == "Deployment") | .spec.template.spec.containers[0].resources.requests.memory' "$live")")"
gen_lim="$(mi "$(yq 'select(.kind == "Deployment") | .spec.template.spec.containers[0].resources.limits.memory' "$live")")"
ctl_req="$(mi "$(yq 'select(.kind == "Deployment") | .spec.template.spec.containers[0].resources.requests.memory' "$OUT/argo-rollouts.yaml")")"
ctl_lim="$(mi "$(yq 'select(.kind == "Deployment") | .spec.template.spec.containers[0].resources.limits.memory' "$OUT/argo-rollouts.yaml")")"
dashboards="$(yq 'select(.kind == "Deployment") | .metadata.name' "$OUT/argo-rollouts.yaml" | grep -c dashboard || true)"
[[ "$dashboards" == 0 ]] || { echo "the Argo Rollouts dashboard is enabled in live values"; exit 1; }
peak_pods=$(( replicas * 2 ))
total_req=$(( peak_pods * app_req + gen_req + ctl_req ))
total_lim=$(( peak_pods * app_lim + gen_lim + ctl_lim ))
printf '\nlive footprint at peak (MiB)    requests  limits\n'
printf '  beacon pods x%-2d               %8d  %6d\n' "$peak_pods" $(( peak_pods * app_req )) $(( peak_pods * app_lim ))
printf '  traffic generator              %8d  %6d\n' "$gen_req" "$gen_lim"
printf '  argo-rollouts controller       %8d  %6d\n' "$ctl_req" "$ctl_lim"
printf '  total (budget %d)             %8d  %6d\n' "$BUDGET_MI" "$total_req" "$total_lim"
(( total_lim <= BUDGET_MI )) || { echo "live limits exceed the ${BUDGET_MI}Mi budget"; exit 1; }

echo "all manifests valid"
