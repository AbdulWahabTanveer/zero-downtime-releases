# 2. Canary by default, blue-green when versions must not mix

**Status:** accepted

## Context

Both strategies avoid downtime; they differ in who meets a bad release, what it costs to run, and whether two versions serve users at the same time.

| | Canary | Blue-green |
|---|---|---|
| Who meets a bad release | a share of users, for one analysis cycle (20% x error rate here) | nobody: it is tested on a preview Service first |
| What judges it | real traffic, by metric analysis | a synthetic smoke test before the switch, real traffic after |
| Extra capacity during a release | one step's worth of pods (1 pod at 20% of 2) | a full second copy |
| Two versions serving users at once | yes, for minutes | no, apart from in-flight requests at the switch |
| Speed | as slow as the steps | one switch after the smoke test |
| Rollback | weight back to 0 | selector back, old pods are still up |

## Decision

The chart supports both (`strategy: canary` or `blueGreen`) with the same pod spec, the same SLO analysis template, and the same CI test.

- **Canary is the default** and what the live demo runs. Real traffic is a better judge than any smoke test, the exposure is bounded and small, and it needs little extra capacity, which matters on a small shared server.
- **Blue-green** is for services where two versions must not serve users at once: a session format, cache layout or API contract that changes incompatibly, or a client that would see version flip-flop between requests. Also where a one-shot switch is required by an external system. Its pre-promotion gate is a Job running `loadgen` against the preview Service, so the gate is part of the release, not a pipeline step; post-promotion analysis then judges real traffic, with the old pods kept until it passes.

## Consequences

- Canary needs weighted routing to make 20% mean 20% ([ADR 0004](0004-traefik-weighted-routing.md)); blue-green works with any Service-based ingress.
- Canary requires schema and API changes to be compatible across adjacent versions ([database-migrations.md](../database-migrations.md)). Blue-green relaxes that for user traffic, but not for the database: both versions are still running during the switch, and a rollback still runs the old one.
- In blue-green with post-promotion analysis, `scaleDownDelaySeconds` is deliberately not set: with it, the controller cancels the analysis when the delay ends; without it, the old pods stay until the analysis passes.
