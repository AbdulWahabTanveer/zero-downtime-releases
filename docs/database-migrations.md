# Database-safe releases: expand and contract

A canary runs the old and the new version side by side for minutes. Blue-green runs them side by side until the switch, and keeps the old one ready to switch back. A rollback runs the old version against whatever schema the new one left behind. So the rule is simple to state:

> **At every moment, the schema must work for every version that can be running: the current one, the one being released, and the one you might roll back to.**

A migration that renames, drops, or tightens something in the same release as the code that needs it breaks that rule. The fix is to split the change over releases: first *expand* the schema so both versions work, move the data and the code, and only *contract* once nothing uses the old shape.

## Worked example: renaming a column

`accounts.name` becomes `accounts.full_name`. The files are in [`examples/expand-contract`](../examples/expand-contract), and CI runs [`check.sh`](../examples/expand-contract/check.sh) against Postgres 17 to prove the table below: after each migration it runs what each app version does (one write, one read) and checks which ones still work.

| Release | Migration (when) | Code | v1 | v2 | v3 |
|---|---|---|:-:|:-:|:-:|
| 0 | [`000_initial`](../examples/expand-contract/migrations/000_initial.sql) | v1 reads and writes `name` | ok | - | - |
| 1 | [`001_expand`](../examples/expand-contract/migrations/001_expand.sql), before the rollout: add nullable `full_name`, drop NOT NULL on `name` | v2 writes both, reads `coalesce(full_name, name)` | ok | ok | - |
| 1 | [`002_backfill`](../examples/expand-contract/migrations/002_backfill.sql), after v2 is fully promoted: copy `name` into `full_name` in batches | | ok | ok | ok |
| 2 | [`003_enforce`](../examples/expand-contract/migrations/003_enforce.sql), before the rollout: `full_name` NOT NULL | v3 uses only `full_name` | - | ok | ok |
| 3 | [`004_contract`](../examples/expand-contract/migrations/004_contract.sql), once rolling back to v2 is off the table: drop `name` | | - | - | ok |

Read it by release. During release 1, v1 and v2 run together and both work on `001`. During release 2, v2 and v3 run together and both work on `003`; if v3 is aborted, v2 still works. Only release 3 removes anything, and by then v3 is the only version running and the only rollback target.

Why the backfill waits for v2 to be fully promoted: until the last v1 pod is gone, v1 keeps writing rows with no `full_name`. Run it earlier and you need a second pass.

## Rules that keep each step online (Postgres)

- **Set `lock_timeout`** (a few seconds) in every DDL migration. An `ALTER TABLE` that waits behind a long transaction holds its place in the lock queue, and every query on that table queues behind it. Failing fast and retrying is better than an outage.
- **Add columns nullable, without a volatile default.** That is a catalog change. `ADD COLUMN ... DEFAULT now()` or a NOT NULL column with a volatile default rewrites the table.
- **Add constraints `NOT VALID`, then `VALIDATE CONSTRAINT`.** The first step takes a brief lock and checks only new rows; validation scans without blocking writes. With a validated `CHECK (col IS NOT NULL)`, `SET NOT NULL` skips its own scan (Postgres 12+). Foreign keys work the same way.
- **`CREATE INDEX CONCURRENTLY`** (and `DROP INDEX CONCURRENTLY`), outside a transaction. A plain `CREATE INDEX` blocks writes for the whole build.
- **Backfill in batches**, each in its own transaction, with `FOR UPDATE SKIP LOCKED` so it never waits on rows the app is writing.
- **Renames are three releases**, as above. So are type changes that are not binary-compatible: add a new column, dual-write, backfill, switch reads, drop.
- **Enum values**: adding one is safe; removing or renaming one is a contract step.

## Where migrations run

- **Expand** migrations run *before* the new pods start: an Argo CD `PreSync` hook Job (or a Helm `pre-upgrade` hook), so a failed migration stops the sync while the current version keeps serving. Never on application startup: with several replicas starting at once, they race, and a slow migration fails readiness probes.
- **Backfills** run *after* the release is promoted: a `PostSync` hook Job, or a separate release.
- **Contract** migrations are their own release, at least one release after the code stopped using the old shape, and after the window in which you might roll back has passed.

The [`eks-gitops-platform`](https://github.com/AbdulWahabTanveer/eks-gitops-platform) reference project runs its migrations as a sync-wave Job before the API, in this way.

## Rolling back

Because every phase works for the previous version, rolling back the code is always safe and never needs a down-migration. Down-migrations that drop what an expand added are rarely worth writing: the extra nullable column is harmless, and dropping it is just the contract step of a release you no longer want.
