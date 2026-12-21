# Architecture

## The pieces

```mermaid
flowchart LR
  Git[(Git: chart + live/values.yaml)] -->|sync| ArgoCD[Argo CD]
  ArgoCD -->|applies| Rollout[Rollout beacon]
  Controller[Argo Rollouts controller<br/>namespaced] -->|watches| Rollout
  Controller -->|creates, scales| RSold[ReplicaSet stable]
  Controller -->|creates, scales| RSnew[ReplicaSet canary]
  Controller -->|sets weights| TS[TraefikService<br/>weighted]
  Controller -->|runs| AR[AnalysisRun]
  AR -->|PromQL by pod-template-hash| Prom[(Prometheus)]
  Prom -->|scrapes /metrics| RSold
  Prom -->|scrapes /metrics| RSnew
  User((Visitor)) --> Nginx[host nginx<br/>TLS] --> Traefik --> IR[IngressRoute] --> TS
  TS -->|100 - w| SvcS[Service beacon-stable] --> RSold
  TS -->|w| SvcC[Service beacon-canary] --> RSnew
  Gen[traffic generator<br/>1 req/s] --> Traefik
  Grafana -->|dashboards by version| Prom
```

- **Argo CD** applies what is in Git and nothing else. A release starts when a commit changes the pod template (image tag, colour, fault settings).
- **Argo Rollouts** turns that change into a release: it creates the new ReplicaSet, points `beacon-canary` at it, moves traffic in steps by rewriting the two weights in the `TraefikService`, and runs the analysis. It is the only thing that changes weights and Service selectors, and Argo CD is told to leave those fields alone ([live/argocd-apps/zero-downtime-releases.yaml](../live/argocd-apps/zero-downtime-releases.yaml)).
- **Traefik** splits requests by weight, independent of pod counts ([ADR 0004](adr/0004-traefik-weighted-routing.md)).
- **Prometheus** scrapes every pod by annotation and copies the pod's labels, including `rollouts-pod-template-hash`. That label is what lets a query ask about the new pods only.
- **beacon** labels every metric with its version, so dashboards split by release without joins.

## A canary release

```mermaid
sequenceDiagram
  autonumber
  participant G as Git / Argo CD
  participant C as Rollouts controller
  participant T as TraefikService
  participant P as Prometheus
  G->>C: Rollout template changed (2.0.0)
  C->>C: create canary ReplicaSet, wait until Ready
  C->>T: canary 20, stable 80
  C->>P: start background AnalysisRun (pod-hash = canary)
  loop every interval, after initialDelay
    P-->>C: request rate, 5xx ratio, p95 of canary pods
  end
  C->>C: pause 2m
  C->>T: canary 50, stable 50
  C->>C: pause 2m
  C->>C: canary becomes stable (stable Service points at it)
  C->>T: canary 0, stable 100
  C->>C: old ReplicaSet scaled down after scaleDownDelaySeconds
```

If any analysis metric fails twice, the controller aborts: weights go back to 0/100 in one update, the canary ReplicaSet is scaled down after `abortScaleDownDelaySeconds`, and the Rollout is `Degraded` until Git changes (revert) or someone retries. Requests in flight on the canary finish: its pods leave the endpoints first, then drain (below).

What users see during a bad canary is bounded by the first step: at 20% weight and a 30% error rate, 6% of requests fail for about `initialDelay + interval` (90 seconds with the live values). The end-to-end test asserts a budget of 10% for that phase.

## A blue-green release

```mermaid
flowchart LR
  New[new ReplicaSet<br/>full size] --> Prev[beacon-preview]
  Smoke[smoke Job<br/>loadgen 20 req/s] --> Prev
  Prev -->|smoke passes| Switch{switch beacon-active}
  Switch --> Post[post-promotion analysis<br/>on real traffic]
  Post -->|passes| Done[old ReplicaSet scaled down]
  Post -->|fails| Back[active switched back<br/>old pods still running]
  Prev -->|smoke fails| Abort[aborted, users never saw it]
```

The new version gets no user traffic until a Job has sent it steady requests and found errors and p95 under the limits. Promotion is one selector change. The old pods stay up until post-promotion analysis passes, so switching back is just as quick. The cost is running two full copies during a release ([ADR 0002](adr/0002-canary-and-blue-green.md)).

## Shutting down without dropping requests

Every pod leaves in this order, which is what makes "zero failed requests" hold when old pods are scaled down:

1. The controller moves traffic away (weight 0 or selector switch), then waits `scaleDownDelaySeconds` (30s) before scaling the old ReplicaSet down. Traefik and kube-proxy have long since picked up the change.
2. Kubernetes marks the pod terminating and removes it from EndpointSlices. The `preStop` hook sleeps 5s, so the pod keeps serving anything still routed to it.
3. SIGTERM: beacon fails `/readyz`, stops accepting connections, finishes in-flight requests (up to 20s) and closes idle keep-alive connections.

beacon's idle timeout (120s) is longer than Traefik's (90s), so Traefik never reuses a connection the backend has just closed.

## What is measured

| Metric | Labels | Used by |
|---|---|---|
| `http_requests_total` | `version`, `route`, `method`, `code` (+ pod labels from the scrape) | analysis (rate, 5xx ratio), dashboard |
| `http_request_duration_seconds` | `version`, `route`, `method` | analysis (p95), dashboard |
| `beacon_build_info` | `version`, `commit`, `color` | dashboard (pods and versions serving) |
| `rollout_info`, `analysis_run_metric_phase` | from the controller | dashboard (phase, measurements) |
| `traefik_service_requests_total` | `service` | dashboard (the edge's view of the split) |

Only user routes are counted. Probes and scrapes are not, so they cannot dilute the error ratio. The success and error series for each route exist from startup at zero, so the first errors of a new version show up in the first rate window instead of after a second sample.

## Database changes

Two versions of the app run at the same time during every release, and a rollback runs the old version against the new schema. Schema changes therefore follow expand/contract: [database-migrations.md](database-migrations.md).
