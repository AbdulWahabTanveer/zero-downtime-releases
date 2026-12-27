# Decisions

## Argo Rollouts, not Flagger

Flagger can do all of this too. It works by creating a second `-primary` Deployment next to yours, and Argo CD then shows objects that aren't in Git. With Argo Rollouts, what Git declares is what runs, and Argo CD understands its health states. The cost is that the workload is a `Rollout` and no longer a `Deployment`, which some tools don't recognise.

## Canary by default

Real traffic judges a release better than any smoke test, and a canary only needs one extra pod until its last step, where blue-green keeps a full second copy the whole time. The cost is that some users meet a bad release: 20% of traffic times its error rate, for about 90 seconds with the live timings.

Blue-green is the better choice when two versions can't serve users side by side, say after a change to the session format. Set `strategy: blueGreen`. The new version then has to pass a smoke test on a private Service, and the old pods stay up until real traffic has confirmed the switch.

## Traefik weights

Without weighted routing the split follows the number of pods, and with two replicas the smallest step would be a third. Traefik splits by request.

The controller writes the weights, so Git leaves them out and Argo CD ignores them. Otherwise a sync in the middle of a release would move traffic. `scripts/validate.sh` fails if a weight turns up in the chart. The Gateway API would be more portable, but the shared cluster would have needed its CRDs and a controller plugin.

## The timings

`rate()` needs a few samples, so its window is at least four scrape intervals. The first reading waits until the canary has had traffic for a minute. One bad reading is allowed and the second aborts.

p95 is compared with 300 ms because that's a bucket boundary in the histogram. In between two boundaries Prometheus only estimates.

If Prometheus can't be reached, the release aborts on the fifth failed query in a row, which is the default in Argo Rollouts.

## Shutting down

Zero failed requests depends mostly on how old pods leave:

1. Traffic moves away first. The old pods stay for another 30 seconds.
2. A pod that is told to stop sleeps five seconds (`preStop`) while the rest of the cluster notices.
3. Then beacon gets SIGTERM, fails its readiness check and finishes what it's working on.

Its idle timeout is 120 seconds because Traefik's is 90. If the server closed idle connections first, Traefik could pick one that had just died.

## Things that went wrong

- The first blue-green runs rejected good releases. The smoke test started together with the new pods and counted the requests that came before they were ready. `loadgen` got a `-wait` flag.
- `scaleDownDelaySeconds` together with post-promotion analysis cancels the analysis when the delay ends, so blue-green doesn't set it.
- With a 5-second scrape interval, Prometheus rejected its config because the default timeout is 10.
