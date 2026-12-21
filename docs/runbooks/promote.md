# Release and promote

## Start a release

A release is a change to the pod template in Git: on the live demo, `image.tag` (and `release.color`) in [`live/values.yaml`](../../live/values.yaml). Merge it; Argo CD syncs within a minute and Argo Rollouts takes over. Nothing else needs doing: with the default steps the release promotes itself in about seven minutes if analysis passes.

New image tags come from the release workflow: push a tag `vX.Y.Z` and it publishes `X.Y.Z` and `X.Y.Z-faulty`.

## Watch it

```bash
kubectl argo rollouts get rollout beacon -n zero-downtime --watch
```

Shows the steps, the current weight, both ReplicaSets and the AnalysisRun with each metric's last value. Elsewhere:

- The page (https://releases.demos.bitsaway.com): squares change colour as traffic moves.
- Grafana, "Zero-downtime releases: canary vs stable": traffic share, error ratio and p95 per version.
- Argo CD: the `zero-downtime-releases` app is Progressing, Suspended during a pause, Healthy when done.

## Promote by hand

You rarely need to. When you do:

| Situation | Command | Effect |
|---|---|---|
| Skip the rest of the current pause | `kubectl argo rollouts promote beacon -n zero-downtime` | next step now; analysis keeps running |
| Blue-green with `autoPromotionEnabled: false`, smoke test passed | same | switches the active Service |
| Emergency fix must go out now | `kubectl argo rollouts promote beacon -n zero-downtime --full` | skips all remaining steps **and analysis** |

`--full` removes the safety net. Use it only when the version being released is the fix for something worse, and watch the dashboard afterwards.

These commands change the Rollout's status, not its spec, so Argo CD does not undo them. On the live cluster Argo CD is read-only for anonymous users; a logged-in admin can also use the Rollout's actions in the Argo CD UI.

## After a release

- `kubectl argo rollouts get rollout beacon -n zero-downtime` shows `Status: Healthy`, one ReplicaSet `stable`, the old one `ScaledDown`.
- Grafana: the old version's line has ended, error ratio flat across the release annotation.
