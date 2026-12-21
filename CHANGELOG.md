# Changelog

## 1.0.0

- `beacon`, a small Go service with probes, graceful shutdown, Prometheus metrics labelled by version, and a fault switch for demonstrating a bad release; `loadgen`, the client used by the tests, the blue-green smoke check and the live traffic generator.
- Helm chart on Argo Rollouts: canary with Traefik weighted routing and background Prometheus analysis, or blue-green with a pre-promotion smoke test and post-promotion analysis. Restricted pod security, NetworkPolicies, PDB.
- CI: Go tests, chart rendering and schema validation (including the live memory budget), image and misconfiguration scans, the expand/contract migration example on Postgres, and the release test on kind for both strategies.
- Live overlay for a shared k3s server: namespaced Argo Rollouts controller, Argo CD Applications, Grafana dashboard.
