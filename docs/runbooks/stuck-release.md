# A release is stuck

```bash
kubectl argo rollouts get rollout beacon -n zero-downtime
kubectl -n zero-downtime get events --sort-by=.lastTimestamp | tail -30
```

| You see | Cause | Do |
|---|---|---|
| `Paused`, with a timer | A normal step | Wait |
| `Paused - BlueGreenPause` | `autoPromotionEnabled` is false | [Promote or abort](release.md) |
| New pods not Ready or `Pending` | Bad image, crash, or no memory left on the node | `describe` the pod. It aborts by itself after five minutes. |
| `TraefikServiceUpdateError` | The controller can't change the weights | `kubectl -n zero-downtime logs deploy/argo-rollouts`, then its Role |
| AnalysisRun `Error` | Prometheus is down, or the query is wrong | The message has the details. Fix it, then `retry`. |
| Failed on `request-rate` | The new pods got no traffic | Is the traffic generator running? Then check the IngressRoute and NetworkPolicy. |
| `OutOfSync` in the middle of a release | `ignoreDifferences` is missing | Restore it from [the Application](../../live/argocd-apps/zero-downtime-releases.yaml) |
| Smoke test Job doesn't start | Pod Security or a NetworkPolicy | `describe` the Job |

Leave the ReplicaSets, Service selectors and Traefik weights alone. The controller overwrites them.
