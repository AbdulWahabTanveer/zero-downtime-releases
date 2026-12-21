# Everything CI does, runnable locally. Needs Go and Docker; kind, kubectl, the argo rollouts
# kubectl plugin, helm, yq and jq for the kind-* and e2e targets; helm, yq and kubeconform for validate.
CLUSTER  ?= zdr
NS       ?= zero-downtime
STRATEGY ?= canary
IMG      := ghcr.io/abdulwahabtanveer/zero-downtime-releases
TAG      ?= local

.PHONY: test validate image run bin/loadgen kind-up e2e kind-reset kind-dashboard kind-down

test:
	test -z "$$(gofmt -l .)"
	go vet ./...
	go test -race -count=1 ./...

validate:
	scripts/validate.sh

image:
	docker build -t $(IMG):$(TAG) --build-arg APP_VERSION=$(TAG) .

# The service on http://localhost:8080. Try FAULT_ERROR_RATE=0.3 or FAULT_LATENCY=400ms.
run:
	APP_VERSION=$(TAG) SHUTDOWN_DELAY=2s go run ./cmd/beacon

bin/loadgen:
	go build -o bin/loadgen ./cmd/loadgen

# A kind cluster with Traefik, Prometheus and Argo Rollouts, and three builds of the app loaded.
# The page is then at http://beacon.ci.local:8080 (add "127.0.0.1 beacon.ci.local" to your hosts file).
kind-up:
	CLUSTER=$(CLUSTER) NS=$(NS) scripts/kind-up.sh

# The release test: a good release with zero failed requests, then a faulty one that must be aborted.
# STRATEGY=canary or STRATEGY=blueGreen; run `make kind-reset` between the two.
e2e: bin/loadgen
	NS=$(NS) scripts/e2e.sh $(STRATEGY)

kind-reset:
	-helm uninstall beacon -n $(NS) --wait

# Argo Rollouts' UI on http://localhost:3100, through your own kubeconfig.
kind-dashboard:
	kubectl argo rollouts dashboard -n $(NS)

kind-down:
	kind delete cluster --name $(CLUSTER)
