# 3. Analysis metrics, thresholds and timings

**Status:** accepted

## Context

The analysis decides, without a person, whether a release continues. It has to catch a bad release quickly, not abort good ones on noise, and not pass a release it could not actually observe.

## Decision

One `AnalysisTemplate` ([`charts/beacon/templates/analysis.yaml`](../../charts/beacon/templates/analysis.yaml)) with three Prometheus metrics, each scoped to the new ReplicaSet's pods by `rollouts_pod_template_hash`:

| Metric | Passes when | Why this threshold |
|---|---|---|
| `request-rate` | at least `minRequestRate` req/s reached the new pods | No data is not a pass. Without this guard, a canary that receives nothing (routing broken, pods not in the Service) would "pass" with zero errors. |
| `error-ratio` | 5xx / all requests <= 1% | The service normally serves no errors. 1% is far above its baseline and far below what a broken release produces; it is the SLO a release must not burn. |
| `latency-p95` | p95 <= 300 ms | Normal p95 is about 5 ms. 300 ms is where users notice; it is also a histogram bucket boundary, so `histogram_quantile` reports it exactly rather than interpolating. |

The error and latency checks treat an empty or NaN result as a pass, because the traffic guard already fails the release when there is nothing to judge.

Timings, for a 30s scrape interval (live) and a 5s one (CI):

| | Live | CI | Rule |
|---|---|---|---|
| `window` (rate range) | 2m | 30s | at least 4 scrape intervals, so `rate()` has samples to work with |
| `initialDelay` | 60s | 20s | the new pods have taken traffic for most of a window before the first judgement |
| `interval` | 30s | 10s | one new scrape per measurement |
| `failureLimit` | 1 | 1 | the second failed measurement aborts; one noisy sample does not |
| steps | 20% 3m, 50% 3m | 20% 45s, 50% 45s | each pause covers several measurements |

The canary runs this as **background analysis** from step 1 until promotion, so a failure at any step aborts. Blue-green runs it as **post-promotion analysis** with a fixed count; before the switch it runs a smoke Job instead, because the preview gets no user traffic for Prometheus to judge.

If Prometheus is unreachable, measurements error; after the default four consecutive errors the analysis errors and the release aborts. A release does not proceed blind.

## Alternatives considered

- **Compare canary to stable** (error ratio relative to the stable pods) instead of an absolute threshold. Better for noisy services whose baseline error rate is not near zero; here the baseline is zero and the absolute rule is easier to reason about. The template is the place to change this: a second query on the stable hash and a condition on the ratio.
- **Judge at the edge** with Traefik's per-Service metrics (`traefik_service_requests_total` for the canary Service). It would also see requests that never reached the app (connection refused, timeouts at the proxy), which app metrics cannot. The dashboard shows it; making it a fourth metric is a reasonable extension for services where crashes, not error responses, are the likely failure.
- **Kayenta-style statistical judgement.** Worth it at high traffic; with a few requests per second it adds machinery without better answers.

## Consequences

- A bad release is detected about `initialDelay + interval` after it gets traffic: about 90 s live, 30 s in CI. The canary's exposure until then is its weight times its error rate.
- On the live demo the analysis depends on the 1 req/s traffic generator. If it stops, releases abort on `request-rate`, which is the intended behaviour.
- Thresholds live in `values.yaml`; a change to them goes with a change to this ADR.
