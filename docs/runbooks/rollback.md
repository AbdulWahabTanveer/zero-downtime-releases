# Roll back

Git is the source of truth, so a rollback is a revert.

## A release that was aborted

Revert the commit that started it:

```bash
git log --oneline -- live/values.yaml | head     # find the release commit
git revert <commit> && git push                  # or revert the pull request on GitHub
```

The template matches the stable ReplicaSet again, so Argo Rollouts marks the Rollout Healthy without starting pods or moving traffic.

## A release that was promoted and is bad

Same revert. The previous version is within the rollback window (`rollbackWindow.revisions: 2`), so it is promoted at once: no steps, no analysis, because it was already judged when it was released. The old ReplicaSet was scaled down after promotion, so new pods start first (seconds for this service); traffic moves only when they are Ready, and nothing is dropped.

For a faster switch in an emergency, while the revert is on its way:

```bash
kubectl argo rollouts undo beacon -n zero-downtime   # previous revision, steps skipped by the window
```

Argo CD's self-heal will put the spec back to what Git says within a minute, so **follow up with the Git revert**, or the bad version comes back.

## If a database migration was involved

Each migration in the release kept the previous version working (expand only), so rolling back the code is safe and needs no down-migration. If a release did contract the schema (dropped or tightened something), it broke the rule in [database-migrations.md](../database-migrations.md): restore from the expand state forward rather than improvising a down-migration under pressure.

## Check afterwards

- `kubectl argo rollouts get rollout beacon -n zero-downtime`: Healthy, the intended version stable.
- The page and Grafana: only the intended version answering, error ratio back to zero.
- Argo CD: Synced and Healthy.
