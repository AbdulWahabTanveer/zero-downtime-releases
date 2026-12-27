# Database changes during a release

During a canary, two versions of the app use the same database. After a rollback, the old version runs on whatever the new one left behind. So the schema has to work for the current version, the next one and the one you might go back to.

A rename breaks that if you do it in one step. Spread over three releases, it doesn't. This is `accounts.name` becoming `full_name`, with the SQL in [`examples/expand-contract`](../examples/expand-contract):

| Release | Migration | App | v1 | v2 | v3 |
|---|---|---|:-:|:-:|:-:|
| | `000_initial` | v1 uses `name` | ok | | |
| 1, before | `001_expand`: add `full_name`, allow `name` to be empty | v2 writes both | ok | ok | |
| 1, after | `002_backfill`: copy the old rows | | ok | ok | ok |
| 2, before | `003_enforce`: `full_name` is required | v3 uses `full_name` | | ok | ok |
| 3 | `004_contract`: drop `name` | | | | ok |

CI runs [`check.sh`](../examples/expand-contract/check.sh) against Postgres 17. After each migration it does a write and a read as every version, and compares the result with this table.

The backfill waits until v2 has fully replaced v1. Before that, v1 is still adding rows without a `full_name`.

## In Postgres

- Set `lock_timeout`. An `ALTER TABLE` waiting for a long query makes every later query on that table wait behind it.
- Add constraints as `NOT VALID` and validate them in a second step. Validation doesn't block writes.
- Use `CREATE INDEX CONCURRENTLY`.
- Backfill in small batches, each in its own transaction.

Run the "before" migrations from a hook that finishes before new pods start (`PreSync` in Argo CD), not when the app boots. Several pods would run them at once, and a slow one would fail its readiness check.

`beacon` has no database, so this example isn't part of the release test. [eks-gitops-platform](https://github.com/AbdulWahabTanveer/eks-gitops-platform) has a migration job that runs before the app.
