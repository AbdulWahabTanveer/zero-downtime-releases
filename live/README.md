# The live setup

https://releases.demos.bitsaway.com runs on a small k3s server that other things share. Argo CD reads this folder and the chart from `main`, so **a merge that changes the pod template starts a release there**.

The cluster has to have Traefik v3 with its CRDs, a Prometheus that scrapes pods by annotation, Argo CD, and Kubernetes 1.30 or newer. To add it, copy both files from `argocd-apps/` to the folder your root Application watches, and merge `grafana-dashboard.yaml` into the Grafana values.

Everything has to fit in 250 MiB, and `scripts/validate.sh` checks that against the rendered limits. It's at 208 MiB with old and new pods both running. That's also why the Argo Rollouts controller only watches this namespace. Its dashboard is off because it has no login.

To show an abort, set `image.tag` to a `-faulty` tag, merge, and watch the squares on the page. Revert afterwards.

Removing the Applications keeps the Argo Rollouts CRDs, so nothing else that uses them gets deleted. Drop them by hand if you're sure.
