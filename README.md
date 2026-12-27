# zero-downtime-releases

What happens when a release starts fine, passes its health checks and then fails 30% of requests? A normal Kubernetes rollout sends it to everyone. This one sends it 20% of the traffic, asks Prometheus how it's doing, and takes the traffic away again without anyone touching it.

It uses Argo Rollouts, with Traefik splitting the traffic. The thing being released is `beacon`, a small Go service that tells you which version answered. This is a reference implementation I built on my own, not client work.

[![ci](https://github.com/AbdulWahabTanveer/zero-downtime-releases/actions/workflows/ci.yml/badge.svg)](https://github.com/AbdulWahabTanveer/zero-downtime-releases/actions/workflows/ci.yml)

https://releases.demos.bitsaway.com runs the same chart, deployed by [Argo CD](https://argocd.demos.bitsaway.com/applications/argocd/zero-downtime-releases) (read-only, no login). The page draws one square per answer, coloured by version.

## The test

CI does two releases on a kind cluster while a client sends 20 requests a second through Traefik. The first is good, the second is built to fail. One run on `main` ([scripts/e2e.sh](scripts/e2e.sh), canary):

| | Requests | Failed |
|---|---:|---:|
| Good release, 1.0.0 to 2.0.0 | 2,222 | 0 |
| Faulty release, aborted by its analysis | 1,019 | 40 |
| After the abort, all answered by 2.0.0 | 399 | 0 |

The job fails if a good release loses a single request, or if a faulty one costs more than 10%. The same test runs for blue-green, where the faulty build never reaches users at all.

## How a canary is judged

```mermaid
flowchart LR
  Git[new image tag in Git] --> A[20%] --> B[50%] --> C[100%]
  A -.-> Q{Prometheus:<br/>enough traffic?<br/>errors under 1%?<br/>p95 under 300 ms?}
  B -.-> Q
  Q -->|two bad readings| X[weight back to 0]
```

The queries only look at the new pods, so a healthy old version can't hide a bad new one. And a canary that gets no traffic fails, because no errors out of no requests proves nothing. It's all in [`analysis.yaml`](charts/beacon/templates/analysis.yaml) and [`rollout.yaml`](charts/beacon/templates/rollout.yaml).

## Try it

```bash
make kind-up      # kind, Traefik, Prometheus, Argo Rollouts, three builds of beacon
make e2e          # canary
make kind-reset && make e2e STRATEGY=blueGreen
make kind-down
```

You need Go, Docker, kind, kubectl with the [Argo Rollouts plugin](https://argo-rollouts.readthedocs.io/en/stable/installation/#kubectl-plugin-installation), Helm, yq and jq. `make run` starts only the service, and `FAULT_ERROR_RATE=0.3 make run` a broken one.

## Limits

- "Zero failed requests" is measured at 20 requests a second on one node. I haven't tested it under heavy load.
- The live site gets its traffic from a client sending one request a second. If that stops while nobody is visiting, the next release aborts.
- The error limit is absolute. A service that always has a few errors should compare the canary with the old version.
- There's no session stickiness, so during a canary one visitor sees both versions.

[Decisions](docs/decisions.md) · [Database changes during a release](docs/database-migrations.md) · [Release, abort, roll back](docs/runbooks/release.md) · [A release is stuck](docs/runbooks/stuck-release.md) · [Live setup](live/README.md)
