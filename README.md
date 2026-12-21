# zero-downtime-releases

Canary and blue-green releases on Kubernetes with **Argo Rollouts**, where **Prometheus** analysis decides whether a release goes ahead and a bad one rolls itself back. Traffic is split by **Traefik** weights; **Argo CD** applies everything from Git. A small Go service, `beacon`, is the thing being released: it reports which version answered each request and can be built to fail on purpose.

[![ci](https://github.com/AbdulWahabTanveer/zero-downtime-releases/actions/workflows/ci.yml/badge.svg)](https://github.com/AbdulWahabTanveer/zero-downtime-releases/actions/workflows/ci.yml)
[![live](https://argocd.demos.bitsaway.com/api/badge?name=zero-downtime-releases&revision=true&showAppName=true)](https://argocd.demos.bitsaway.com/applications/argocd/zero-downtime-releases)
[![License: MIT](https://img.shields.io/badge/license-MIT-blue.svg)](LICENSE)

This is a reference project: a working example of how I set up releases that do not drop requests, not a product.

## See it running

| | |
|---|---|
| The service | https://releases.demos.bitsaway.com |
| Argo CD (read-only, no login) | https://argocd.demos.bitsaway.com/applications/argocd/zero-downtime-releases |
| Grafana (read-only, no login) | https://grafana.demos.bitsaway.com, dashboard "Zero-downtime releases: canary vs stable" |

The page samples `/api/version` four times a second and draws one square per answer, coloured by the release that sent it. During a canary you watch 20%, then 50%, then all of the squares change colour. When a faulty build is released, its squares appear at 20%, the analysis fails it within about two minutes, and they disappear.

## What CI proves on every commit

The [`e2e`](.github/workflows/ci.yml) job builds three images (1.0.0, 2.0.0, and 3.0.0-faulty, which fails 30% of requests), installs Traefik, Prometheus and Argo Rollouts on kind with the same charts and values as the live cluster, and sends 20 requests per second through Traefik the whole time. For both canary and blue-green:

| Phase | Must hold |
|---|---|
| Release 2.0.0 | promoted; **zero failed requests**; traffic moved from 1.0.0 to 2.0.0 |
| Release 3.0.0-faulty | **aborted by a failed AnalysisRun**, Rollout `Degraded`; no connection errors; failures only from the faulty build. Canary: at most 10% of requests failed in that phase (expected: 20% weight x 30% = 6%). Blue-green: zero failed, users never reached it. |
| After the abort | 20 s of traffic, **zero failures, every answer from 2.0.0**; canary weight back to 0 |

Each run's numbers are in the job summary and uploaded as an artifact. The other jobs: Go tests with the race detector, every chart values combination rendered and schema-checked (Rollout, AnalysisTemplate, Traefik and Argo CD schemas), the live memory budget, Trivy image and misconfiguration scans, and the [expand/contract example](docs/database-migrations.md) against Postgres 17.

## What it covers

| Area | How |
|---|---|
| Canary | Traefik weighted `TraefikService`, steps 20% then 50%, background analysis from the first step; exact percentages with any replica count ([ADR 0004](docs/adr/0004-traefik-weighted-routing.md)) |
| Blue-green | preview Service, a pre-promotion smoke Job (`loadgen` against the preview), automatic promotion, post-promotion analysis with the old pods kept until it passes |
| Analysis | Prometheus, scoped to the new ReplicaSet by pod-template hash: traffic floor, 5xx ratio <= 1%, p95 <= 300 ms; no data is a failure, not a pass ([ADR 0003](docs/adr/0003-analysis-metrics-and-thresholds.md)) |
| Rollback | automatic abort on failed analysis or a progress deadline; a Git revert within the rollback window skips steps and analysis |
| Zero-downtime mechanics | readiness that fails on SIGTERM, a preStop wait, in-flight drain, keep-alive timeouts longer than the proxy's, a scale-down delay after traffic moves, a PDB |
| Database changes | expand/contract, with a worked rename checked against Postgres for every phase and app version ([docs](docs/database-migrations.md)) |
| Security | restricted Pod Security, non-root read-only distroless image, all capabilities dropped, default-deny NetworkPolicies, Argo Rollouts namespaced with a Role instead of cluster-wide access |
| GitOps | Argo CD Applications that ignore exactly the fields the controller owns, so a sync never moves traffic mid-release |
| Observability | metrics labelled by version, a provisioned Grafana dashboard (traffic share, error ratio and p95 per release, the edge's view, analysis measurements) |

## Ten-minute tour for reviewers

1. [`docs/architecture.md`](docs/architecture.md): the diagrams and the shutdown sequence.
2. [`charts/beacon/templates/rollout.yaml`](charts/beacon/templates/rollout.yaml) and [`analysis.yaml`](charts/beacon/templates/analysis.yaml): the release and its gate.
3. [`scripts/e2e.sh`](scripts/e2e.sh): what "zero downtime" is tested against.
4. [`live/`](live): the same chart on a shared single-node k3s server, in 208 MiB at peak.
5. [`docs/adr/`](docs/adr) and [`docs/runbooks/`](docs/runbooks): the decisions, and what to do when a release goes wrong.

## Repository layout

```
cmd/beacon, internal/beacon    The service: page, /api/version, probes, metrics, graceful shutdown, fault switch
cmd/loadgen, internal/loadgen  Steady traffic with a JSON summary by status and version (tests, smoke Job, live traffic)
charts/beacon                  The Helm chart: Rollout (canary or blue-green), AnalysisTemplates, Traefik routes, policies
ci/                            kind config, add-on values and the sped-up chart values the e2e test uses
live/                          The live copy: values, Argo Rollouts values, Argo CD Applications, Grafana provisioning
dashboards/                    Grafana dashboard JSON
examples/expand-contract       A column rename in five migrations, with a check of every phase against every version
scripts/                       validate.sh (render + schemas + budget), kind-up.sh, e2e.sh
docs/                          Architecture, database migrations, ADRs, runbooks
```

## Try it locally

Needs Go, Docker, [kind](https://kind.sigs.k8s.io), kubectl, the [Argo Rollouts kubectl plugin](https://argo-rollouts.readthedocs.io/en/stable/installation/#kubectl-plugin-installation), Helm, yq and jq.

```bash
make kind-up                   # kind cluster, Traefik, Prometheus, Argo Rollouts, three builds of the app
make e2e                       # the canary test CI runs; then: make kind-reset e2e STRATEGY=blueGreen
make kind-dashboard            # Argo Rollouts UI on http://localhost:3100
make kind-down
```

Traefik is published on `127.0.0.1:8080`; add `127.0.0.1 beacon.ci.local` to your hosts file to open the page. To drive a release by hand:

```bash
helm upgrade beacon charts/beacon -n zero-downtime -f ci/values-canary.yaml --server-side=false \
  --set image.tag=3.0.0-faulty --set release.color=red
kubectl argo rollouts get rollout beacon -n zero-downtime --watch
```

Without a cluster:

```bash
make test        # Go tests with the race detector
make validate    # render every values combination, schema-check, memory budget
make run         # the service on http://localhost:8080; FAULT_ERROR_RATE=0.3 make run for a bad one
```

## Docs

- [Architecture](docs/architecture.md) · [Database-safe releases](docs/database-migrations.md) · [Live copy](live/README.md)
- Decisions: [Argo Rollouts](docs/adr/0001-argo-rollouts.md) · [Canary and blue-green](docs/adr/0002-canary-and-blue-green.md) · [Analysis metrics and thresholds](docs/adr/0003-analysis-metrics-and-thresholds.md) · [Traefik weighted routing](docs/adr/0004-traefik-weighted-routing.md) · [Live on shared k3s](docs/adr/0005-live-on-shared-k3s.md)
- Runbooks: [Release and promote](docs/runbooks/promote.md) · [Abort](docs/runbooks/abort.md) · [Roll back](docs/runbooks/rollback.md) · [A release stuck in a step](docs/runbooks/stuck-release.md)

## Contributing

Issues and pull requests are welcome; see [CONTRIBUTING.md](CONTRIBUTING.md). Security reports: [SECURITY.md](SECURITY.md).

## License

[MIT](LICENSE) © Abdul Wahab Tanveer
