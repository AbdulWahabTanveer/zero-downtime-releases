# Contributing

Thanks for taking a look. Small, focused pull requests are easiest to review.

1. Open an issue first for anything larger than a fix, so we can agree on the approach.
2. Run the checks CI runs: `make test validate`. Changes to the chart, the analysis or the app should also pass the release test: `make kind-up e2e` (or let CI run it).
3. Thresholds and timings are decisions: change them in `charts/beacon/values.yaml` and update [ADR 0003](docs/adr/0003-analysis-metrics-and-thresholds.md) in the same pull request.
4. Use [Conventional Commits](https://www.conventionalcommits.org) (`feat:`, `fix:`, `docs:`, `release(live):` for a change to `live/values.yaml`).
5. A decision that changes how releases work gets an ADR in `docs/adr/`.
