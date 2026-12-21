# Abort a release

Analysis aborts a bad release on its own. Abort by hand when you see something it does not measure: wrong content, a broken page, a dependency complaining.

```bash
kubectl argo rollouts abort beacon -n zero-downtime
```

What happens, for a canary: the canary's weight goes to 0 in one update, its pods are scaled down after 30 s (`abortScaleDownDelaySeconds`), the stable version carries all traffic. For blue-green before the switch: the preview is scaled down; users never saw it. After the switch (during post-promotion analysis): the active Service goes back to the old pods, which are still running.

## After an abort

The Rollout is `Degraded` (Argo CD shows the app Degraded) because Git still asks for the version that was aborted. Pick one:

1. **The release is bad: revert it in Git.** Revert the commit that started it. The template now matches the stable ReplicaSet, so the Rollout is Healthy at once, with no new pods and no traffic change. This is the normal path; see [rollback](rollback.md).
2. **The abort was a false alarm** (a dependency blipped, the threshold was wrong for this release): fix the cause, then
   ```bash
   kubectl argo rollouts retry rollout beacon -n zero-downtime
   ```
   The release starts again from step 0, with fresh analysis.

Do not leave a Rollout Degraded: the next commit to the chart would start from that state and confuse whoever looks next.

## Find out why it aborted

```bash
kubectl argo rollouts get rollout beacon -n zero-downtime           # which step, which AnalysisRun
kubectl -n zero-downtime get analysisrun                            # newest is last
kubectl -n zero-downtime describe analysisrun <name>                # each metric, each measurement, the query result
```

The metric that failed and its measured value are in the AnalysisRun's status: `error-ratio` with `0.3` means the new version served 30% errors; `request-rate` with `0` means it got no traffic (see [stuck release](stuck-release.md)).
