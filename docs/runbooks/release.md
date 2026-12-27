# Release, abort, roll back

```bash
kubectl argo rollouts get rollout beacon -n zero-downtime --watch
```

## Release

Change `image.tag` and `release.color` in [`live/values.yaml`](../../live/values.yaml) and merge. It takes about seven minutes and promotes itself. Pushing a tag `v1.1.0` builds the images `1.1.0` and `1.1.0-faulty`.

To skip the current pause: `kubectl argo rollouts promote beacon -n zero-downtime`. Adding `--full` also skips the analysis. That's only for a fix that can't wait.

## Abort

A failed analysis does this for you. By hand:

```bash
kubectl argo rollouts abort beacon -n zero-downtime
```

Traffic is back on the old version right away. The Rollout stays `Degraded` because Git still asks for the new one, so do one of these:

- The release was bad: revert the commit. No pods restart.
- It was a false alarm: `kubectl argo rollouts retry rollout beacon -n zero-downtime`.

To see why it aborted, look at the last AnalysisRun. It has every reading.

```bash
kubectl -n zero-downtime get analysisrun
kubectl -n zero-downtime describe analysisrun <name>
```

## Roll back a release that already finished

Revert the commit. One of the last two versions goes straight to 100% once its pods are ready, without steps or analysis.

`kubectl argo rollouts undo` is quicker, but Argo CD puts the bad version back within minutes unless the revert follows.
