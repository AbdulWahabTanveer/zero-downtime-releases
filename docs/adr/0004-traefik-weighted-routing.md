# 4. Traffic split with a weighted TraefikService

**Status:** accepted

## Context

The live cluster's ingress is Traefik v3 (chart 43.3.1). A canary step of "20%" can be implemented three ways:

1. **Replica-weighted** (no `trafficRouting`): one Service selects old and new pods, and the split is the ratio of pod counts. With 2 replicas the smallest step is 1 new pod in 3, about 33%, and every step changes pod counts. It needs no ingress integration.
2. **Traefik weighted round robin**: a `TraefikService` with two children (the stable and canary Services); Argo Rollouts' built-in Traefik router rewrites their weights at each step.
3. **Gateway API** through the Argo Rollouts Gateway API plugin: an `HTTPRoute` with weighted `backendRefs`. Portable across Gateway implementations, but it needs the Gateway API CRDs and Traefik's Gateway provider enabled on the shared cluster, and a controller plugin downloaded at startup.

## Decision

Option 2. It gives exact percentages with any replica count, works with the Traefik already running (its CRD provider is on), and needs nothing extra in the controller: Argo Rollouts v1.11 targets `traefik.io/v1alpha1` (Traefik v3) by default, and its chart's Role already covers `traefikservices`.

The route is an `IngressRoute` pointing at the `TraefikService`, because a standard `Ingress` cannot reference one. Blue-green does not need weights; its `IngressRoute` points straight at the active Service.

The weights are left out of the manifest. The controller writes them; if Git also had them, every sync would reset the split. Argo CD ignores `.spec.weighted.services[].weight`, and `RespectIgnoreDifferences=true` keeps the live weights if a sync re-applies the object. Helm installs in CI use client-side apply, which leaves an unchanged object alone; a server-side apply would conflict with the controller over the services list.

## Consequences

- The chart is tied to Traefik for canaries. Moving to another ingress means changing `trafficRouting` and the route objects, not the Rollout or the analysis.
- `scripts/validate.sh` fails if a weight appears in the rendered TraefikService, and the e2e test checks that the canary weight is 0 after an abort.
- Each request is routed independently (no stickiness), which is what the page's live sample shows. A service that needs a user to stay on one version during a canary would add Traefik's sticky cookie to the weighted service, or use blue-green.
