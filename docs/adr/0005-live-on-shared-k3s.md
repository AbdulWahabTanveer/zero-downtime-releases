# 5. The live copy runs on a shared single-node k3s server

**Status:** accepted

## Context

The live demo shares a small k3s server (2 vCPU, about 1 GB of memory free) with other services. It already runs Argo CD (app-of-apps), Traefik behind the host's nginx, a community-chart Prometheus with annotation-based scraping, and Grafana. Everything this demo adds must fit in 250 MiB, including Argo Rollouts.

## Decision

- **Argo Rollouts runs namespaced** (`clusterInstall: false`) in the demo's namespace. It caches only that namespace's objects and gets a Role, not cluster-wide write access. One replica, `GOMEMLIMIT` under its 96 MiB limit, RBAC only for the Traefik router.
- **No Argo Rollouts dashboard.** It has no authentication; its read-only mode still shows buttons that fail. The public, read-only Argo CD already shows the Rollout, its ReplicaSets and AnalysisRuns, and Grafana shows the split. The dashboard is one command away locally (`kubectl argo rollouts dashboard`).
- **Small pods.** beacon measured about 8 MiB resident at 200 req/s; it requests 12 MiB with a 24 MiB limit and an 18 MiB `GOMEMLIMIT`. Two replicas, so there is always one serving during a node drain (PDB).
- **A synthetic client** at 1 req/s goes through Traefik like a visitor, so a release always has traffic to judge ([ADR 0003](0003-analysis-metrics-and-thresholds.md)).
- **Reuse what is there.** Prometheus scrapes by annotation, so no ServiceMonitor or Operator; analysis queries `http://prometheus-server.monitoring.svc`. The dashboard is provisioned into the existing Grafana from Git.
- **Same chart, same controller values as CI.** The kind test installs Argo Rollouts with `live/argo-rollouts-values.yaml`, so the namespaced setup is what CI proves.

## Consequences

Peak footprint (old and new ReplicaSet both up during `scaleDownDelaySeconds`): 104 MiB requested, 208 MiB limits; 80 / 160 MiB between releases. `scripts/validate.sh` recomputes this from the rendered manifests and fails above 250 MiB.

A second team on the same cluster wanting Rollouts would get its own namespaced controller, or the cluster would move to one cluster-wide controller; both are supported by the same chart values with `clusterInstall` flipped.
