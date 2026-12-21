# A release stuck in a step

Start with:

```bash
kubectl argo rollouts get rollout beacon -n zero-downtime
kubectl -n zero-downtime get events --sort-by=.lastTimestamp | tail -30
```

The `Status` line and the step marker tell you which case you are in.

| What you see | Cause | Fix |
|---|---|---|
| `Paused - CanaryPauseStep`, timer counting down | a timed pause; normal | wait, or [promote](promote.md) |
| `Paused - CanaryPauseStep`, no timer | a `pause: {}` step (manual gate) someone added | promote when satisfied |
| `Paused - BlueGreenPause` | blue-green with `autoPromotionEnabled: false`, smoke test passed | promote, or abort |
| `Progressing`, canary pods not Ready | image pull error, crash loop, failing readiness | `kubectl -n zero-downtime describe pod -l app.kubernetes.io/component=app`. If not fixed in `progressDeadlineSeconds` (5 min) the release aborts itself. Fix and release again; do not retry a broken image. |
| `Progressing`, canary pods `Pending` | no room on the node (memory) | `kubectl describe pod`; on the shared server, check `kubectl top node`. Same deadline applies. |
| `Progressing`, weights not changing, `TraefikServiceUpdateError` events | the controller cannot update the TraefikService (RBAC, object missing or renamed) | `kubectl -n zero-downtime logs deploy/argo-rollouts`; check the Role has `traefik.io` / `traefikservices`, and that the TraefikService lists both Services by name |
| AnalysisRun `Error` | Prometheus unreachable or the query is invalid | `kubectl describe analysisrun`: the measurement message has the HTTP or PromQL error. After 4 consecutive errors the release aborts; fix Prometheus, then `kubectl argo rollouts retry rollout beacon -n zero-downtime`. |
| AnalysisRun failed on `request-rate` | the new pods got no traffic: traffic generator down, IngressRoute or TraefikService wrong, NetworkPolicy blocking Traefik | `kubectl -n zero-downtime get pods -l app.kubernetes.io/component=traffic`; `curl -H 'Host: releases.demos.bitsaway.com' http://traefik.traefik.svc/api/version` from a pod in the `traefik` namespace |
| Argo CD shows the app `OutOfSync` mid-release on the TraefikService or a Service | `ignoreDifferences` missing from the Application | restore it from [`live/argocd-apps/zero-downtime-releases.yaml`](../../live/argocd-apps/zero-downtime-releases.yaml); never sync with "replace" mid-release |
| Blue-green smoke Job `Pending` or rejected | Pod Security or a NetworkPolicy blocking the Job | `kubectl -n zero-downtime describe job -l app.kubernetes.io/component=analysis`; the Job pods must keep the restricted security context and the `analysis` label |

## Getting out cleanly

- To give up on the release: [abort](abort.md), then revert in Git.
- To keep the release and continue: fix the cause, then `kubectl argo rollouts retry rollout beacon -n zero-downtime` (after an abort) or `promote` (at a pause).
- Never edit the ReplicaSets, the Service selectors or the TraefikService weights by hand: the controller owns them and will fight you.
