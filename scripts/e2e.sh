#!/usr/bin/env bash
# The release test, on a cluster prepared by scripts/kind-up.sh, with steady traffic going
# through Traefik the way a visitor's would:
#   1. install 1.0.0;
#   2. release 2.0.0, a good build: it must be promoted with zero failed requests;
#   3. release 3.0.0-faulty, which fails 30% of requests: analysis must abort it, users may see
#      at most the error budget, and afterwards every request must be answered by 2.0.0.
# Usage: scripts/e2e.sh canary|blueGreen. Needs kubectl, the argo rollouts plugin, helm, jq, yq,
# curl, and bin/loadgen (make bin/loadgen).
set -euo pipefail
cd "$(dirname "$0")/.."

STRATEGY="${1:?usage: e2e.sh canary|blueGreen}"
NS="${NS:-zero-downtime}"
RELEASE=beacon
HOST=beacon.ci.local
URL="${URL:-http://127.0.0.1:8080/api/version}"
LOADGEN="${LOADGEN:-bin/loadgen}"
RPS="${RPS:-20}"
OUT="${OUT:-e2e-results/$STRATEGY}"
# Canary: users meet the faulty build at the first step's weight until analysis aborts it, so at
# most 20% x 30% = 6% of requests fail in that phase. The test allows 10%.
# Blue-green: users never meet it; the budget there is zero.
BUDGET="${BUDGET:-0.10}"
V1=1.0.0
V2=2.0.0
V3=3.0.0-faulty
LOAD_PID=""
mkdir -p "$OUT"

log() { printf '\n==> %s\n' "$*"; }
fail() { echo "::error::$*" >&2; exit 1; }

diagnostics() {
  set +e
  log "diagnostics"
  kubectl argo rollouts get rollout "$RELEASE" -n "$NS"
  kubectl -n "$NS" get analysisruns -o yaml | yq '.items[] | {"name": .metadata.name, "phase": .status.phase,
    "message": .status.message, "metrics": [.status.metricResults[] | {"name": .name, "phase": .phase, "last": .measurements[-1]}]}'
  kubectl -n "$NS" get traefikservice "$RELEASE" -o yaml 2> /dev/null | yq '.spec'
  kubectl -n "$NS" get pods,svc,jobs -o wide
  kubectl -n "$NS" get events --sort-by=.lastTimestamp | tail -40
  kubectl -n "$NS" logs -l app.kubernetes.io/component=analysis --tail=20 --prefix
  kubectl -n "$NS" logs deploy/argo-rollouts --tail=80
}
on_exit() {
  local rc=$?
  if [[ -n "$LOAD_PID" ]]; then kill "$LOAD_PID" 2> /dev/null || true; fi
  if ((rc != 0)); then diagnostics; fi
}
trap on_exit EXIT

deploy() { # tag colour
  log "release $1 ($2, $STRATEGY)"
  # Client-side apply: the controller owns the TraefikService weights, and a server-side apply of
  # the chart would conflict with it over that list.
  helm upgrade --install "$RELEASE" charts/beacon -n "$NS" -f "ci/values-$STRATEGY.yaml" \
    --server-side=false --set image.tag="$1" --set release.color="$2"
}

rollout_status() { kubectl argo rollouts status "$RELEASE" -n "$NS" --timeout "$1"; }

wait_for_version() {
  for _ in $(seq 60); do
    if [[ "$(curl -fsS -m 2 -H "Host: $HOST" "$URL" 2> /dev/null | jq -r .version)" == "$1" ]]; then return 0; fi
    sleep 2
  done
  fail "the ingress never answered with $1"
}

start_load() {
  "$LOADGEN" -url "$URL" -host "$HOST" -rps "$RPS" -out "$OUT/$1.json" > /dev/null 2> "$OUT/$1.log" &
  LOAD_PID=$!
}

stop_load() {
  kill -TERM "$LOAD_PID"
  wait "$LOAD_PID" || true # the summary file is checked below, not the exit code
  LOAD_PID=""
  jq -c '{requests, failed, error_ratio, versions, failures_by_version, statuses, p95_ms}' "$OUT/$1.json"
}

check() { # phase jq-expression message
  jq -e "$2" "$OUT/$1.json" > /dev/null || fail "$1: $3 ($(jq -c '{requests, failed, versions, statuses}' "$OUT/$1.json"))"
}

summary() {
  [[ -n "${GITHUB_STEP_SUMMARY:-}" ]] || return 0
  {
    echo "### $STRATEGY"
    echo
    echo "| Phase | Requests | Failed | Error ratio | Answered by | p95 |"
    echo "|---|---:|---:|---:|---|---:|"
    for phase in good bad after; do
      jq -r --arg p "$phase" '"| \($p) | \(.requests) | \(.failed) | \(.error_ratio * 10000 | round / 100)% | \(.versions | to_entries | map("\(.key): \(.value)") | join(", ")) | \(.p95_ms) ms |"' "$OUT/$phase.json"
    done
    echo
  } >> "$GITHUB_STEP_SUMMARY"
}

log "install $V1"
deploy "$V1" blue
rollout_status 3m
wait_for_version "$V1"

log "good release under $RPS req/s"
start_load good
sleep 10
deploy "$V2" green
rollout_status 8m || fail "the good release was not promoted"
sleep 10 # keep the load on while the old pods drain and scale down
stop_load good
check good '.requests > 0 and .failed == 0 and .dropped == 0' "requests failed during a good release"
check good ".versions[\"$V1\"] > 0 and .versions[\"$V2\"] > 0" "traffic did not move from $V1 to $V2"
wait_for_version "$V2"

log "faulty release under $RPS req/s"
start_load bad
sleep 10
deploy "$V3" red
if rollout_status 8m; then fail "the faulty release was promoted"; fi
phase="$(kubectl -n "$NS" get rollout "$RELEASE" -o jsonpath='{.status.phase}')"
[[ "$phase" == Degraded ]] || fail "rollout phase is $phase, want Degraded"
[[ "$(kubectl -n "$NS" get rollout "$RELEASE" -o jsonpath='{.status.abort}')" == true ]] || fail "the rollout was not aborted"
kubectl -n "$NS" get analysisruns -o json | jq -e '[.items[] | select(.status.phase == "Failed")] | length > 0' > /dev/null ||
  fail "no AnalysisRun failed: the release stopped for another reason"
sleep 10
stop_load bad
check bad '(.statuses.error // 0) == 0' "requests got no answer during the faulty release"
check bad "[.failures_by_version | keys[] | select(. != \"$V3\")] | length == 0" "a build other than the faulty one failed requests"
if [[ "$STRATEGY" == canary ]]; then
  check bad '.failed > 0' "the faulty build never served a request, so the test proved nothing"
  check bad ".error_ratio <= $BUDGET" "users saw more errors than the budget of $BUDGET"
  kubectl -n "$NS" get traefikservice "$RELEASE" -o json |
    jq -e ".spec.weighted.services[] | select(.name == \"$RELEASE-canary\") | .weight == 0" > /dev/null ||
    fail "the canary still has traffic weight after the abort"
else
  check bad ".failed == 0 and (.versions | keys) == [\"$V2\"]" "users were served by the faulty build before promotion"
fi

log "after the abort every request is answered by $V2"
"$LOADGEN" -url "$URL" -host "$HOST" -rps "$RPS" -duration 20s -out "$OUT/after.json" > /dev/null
check after ".failed == 0 and (.versions | keys) == [\"$V2\"]" "traffic is not back on $V2"
jq -c '{requests, failed, versions}' "$OUT/after.json"

log "network policy: the app is reachable through Traefik, not directly from another namespace"
direct="$RELEASE-$([[ "$STRATEGY" == canary ]] && echo stable || echo active).$NS.svc"
kubectl -n default run netpol-check --image=curlimages/curl:8.11.1 --restart=Never --rm -i --quiet --command -- sh -c "
  curl -fsS -m 5 -H 'Host: $HOST' http://traefik.traefik.svc/api/version > /dev/null || { echo 'no route through Traefik'; exit 2; }
  if curl -sS -m 5 http://$direct/healthz; then echo 'reached the app directly'; exit 1; fi
  echo 'blocked as expected'" || fail "network policy check failed"

summary
log "passed: $STRATEGY"
