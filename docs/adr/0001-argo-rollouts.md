# 1. Argo Rollouts for progressive delivery

**Status:** accepted

## Context

A Deployment's rolling update replaces pods gradually, but it judges the new version only by readiness probes. A release that starts fine and then answers 30% of requests with errors passes every probe, reaches 100%, and stays there until a person notices. Rolling back is a second deployment.

We want a release to move traffic to the new version in steps, judge it by what users get (error ratio, latency), and undo itself when it fails, with Argo CD still applying what Git says.

## Options

| | Plain Deployment | Flagger | Argo Rollouts |
|---|---|---|---|
| Unit of release | Deployment | Canary CR wrapping a Deployment; Flagger creates `-primary` copies | Rollout (a Deployment with a `strategy` block) |
| Traffic split by weight | no (by pod count) | yes, many meshes and ingresses | yes, many meshes and ingresses, Traefik built in |
| Metric analysis | no | yes | yes: Prometheus, Job, web and more, reusable templates |
| Blue-green | no | yes | yes, with pre- and post-promotion analysis |
| Manual gates, promote, abort, retry | no | via webhooks | built in, `kubectl argo rollouts` and Argo CD actions |
| Fits Argo CD | yes | yes, but Argo CD shows the generated primary objects as unmanaged | yes: Argo CD has health checks and actions for Rollouts and AnalysisRuns |

## Decision

Use Argo Rollouts. The Rollout is what Git declares, so what Argo CD shows is what runs; there are no generated shadow Deployments. Analysis templates are plain manifests in the chart, reviewed like the rest. Argo CD understands Rollout health (Progressing, Suspended at a pause, Degraded after an abort), so the read-only Argo CD UI doubles as the release view.

Flagger would do the job with Flux or Argo CD; its model of generating `-primary` objects is the main reason not to here.

## Consequences

- One more controller to run and upgrade. It is pinned (chart 2.44.2, Argo Rollouts v1.11.0) and runs namespaced on the shared live cluster ([ADR 0005](0005-live-on-shared-k3s.md)).
- The workload is a `Rollout`, not a `Deployment`: tools that only understand Deployments (some autoscalers, some dashboards) need the Rollout's `scale` subresource or `workloadRef`.
- The controller owns two fields that Git also contains: the TraefikService weights and the Service selectors' pod-template hash. Argo CD ignores them (`ignoreDifferences` with `RespectIgnoreDifferences`), and Helm installs use client-side apply, so neither fights the controller.
- Under GitOps, `kubectl argo rollouts undo` is not a rollback: Argo CD reverts the spec. Rollback is a Git revert ([runbook](../runbooks/rollback.md)).
