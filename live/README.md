# Live copy on a shared k3s server

What runs at https://releases.demos.bitsaway.com, and how to add it to a cluster that Argo CD already manages with an app-of-apps.

## What the cluster must already have

| Piece | Expected | Used for |
|---|---|---|
| Traefik v3 | namespace `traefik`, entry point `web`, CRD provider on | `IngressRoute` and the weighted `TraefikService` |
| Prometheus | `http://prometheus-server.monitoring.svc`, annotation-based pod scraping that maps pod labels | the analysis queries and the dashboard |
| Argo CD | an app-of-apps folder it syncs | the two Applications below |
| Kubernetes | 1.30 or later (the preStop `sleep` action) | |

No Prometheus Operator is needed: pods carry `prometheus.io/scrape` annotations, and the analysis reads the `rollouts_pod_template_hash` label that the community chart's `kubernetes-pods` job copies from the pod.

## Add it

1. Copy [`argocd-apps/argo-rollouts.yaml`](argocd-apps/argo-rollouts.yaml) and [`argocd-apps/zero-downtime-releases.yaml`](argocd-apps/zero-downtime-releases.yaml) into the app-of-apps folder. Argo Rollouts syncs first (wave -3), then the demo (wave 10). Both go to the namespace `zero-downtime`, created with the restricted Pod Security level.
2. Route `releases.demos.bitsaway.com` to Traefik in the host's nginx, like the other demo hostnames, with its DNS record and certificate.
3. Provision the dashboard: merge [`grafana-dashboard.yaml`](grafana-dashboard.yaml) into the Grafana values.
4. Make sure the image `ghcr.io/abdulwahabtanveer/zero-downtime-releases:1.0.0` exists and is public: push the tag `v1.0.0` to run the release workflow.

## Memory

Everything this demo adds, at the peak of a release (old and new ReplicaSet both at full size for `scaleDownDelaySeconds`). `scripts/validate.sh` recomputes this from the rendered manifests and fails CI above 250 MiB.

| | Requests | Limits |
|---|---:|---:|
| beacon pods, 4 at peak (2 between releases), 12 / 24 MiB each | 48 MiB | 96 MiB |
| traffic generator | 8 MiB | 16 MiB |
| Argo Rollouts controller (namespaced) | 48 MiB | 96 MiB |
| **Total at peak** | **104 MiB** | **208 MiB** |
| Between releases | 80 MiB | 160 MiB |

The beacon pod measured about 8 MiB resident under 200 requests per second. The Argo Rollouts dashboard is not deployed; see the comment in [`argo-rollouts-values.yaml`](argo-rollouts-values.yaml).

Shared-server choices:

- **Namespaced controller.** It watches only `zero-downtime`, so it caches this demo's objects rather than every ReplicaSet and Service on the server, and it gets a Role instead of cluster-wide write access.
- **Synthetic traffic.** A 1 req/s client goes through Traefik like a visitor, so a release always has traffic to be judged on. Analysis fails a release that gets too little traffic, rather than passing it.
- **No dashboard on the internet.** The Argo Rollouts dashboard has no authentication. Argo CD (read-only) shows the Rollout, its ReplicaSets and AnalysisRuns; Grafana shows the split.

## Release, break, recover

- Release: change `image.tag` (and `release.color`) in [`values.yaml`](values.yaml) and merge. Watch the page and the Grafana dashboard: 20% of the squares change colour, then 50%, then all of them.
- Show an abort: set `image.tag` to the matching `-faulty` tag (or `fault.errorRate: "0.3"`) and merge. Within about two minutes analysis fails, the canary's squares disappear, and Argo CD shows the app Degraded. Revert the commit to make it Healthy again: [runbook](../docs/runbooks/rollback.md).

## Remove it

Delete the two Applications from the app-of-apps folder. The Argo Rollouts CRDs are kept on purpose (`Delete=false`), so a controller removal never cascades into deleting Rollouts. Once nothing uses them:

```bash
kubectl delete crd rollouts.argoproj.io analysisruns.argoproj.io analysistemplates.argoproj.io \
  clusteranalysistemplates.argoproj.io experiments.argoproj.io
kubectl delete namespace zero-downtime
```
