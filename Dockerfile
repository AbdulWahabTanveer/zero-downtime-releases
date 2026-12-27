# syntax=docker/dockerfile:1.7
# loadgen ships in the same image because the smoke test and the traffic generator run it.
FROM --platform=$BUILDPLATFORM golang:1.27.5-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY cmd ./cmd
COPY internal ./internal
ARG TARGETOS=linux
ARG TARGETARCH=amd64
RUN CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH go build -trimpath -ldflags="-s -w" -o /out/beacon ./cmd/beacon \
 && CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH go build -trimpath -ldflags="-s -w" -o /out/loadgen ./cmd/loadgen

FROM gcr.io/distroless/static-debian13:nonroot@sha256:8ce6dd87e9823c5b48dcfb2c8604714ccb351ce59607327bcc4957448da279b5
ARG APP_VERSION=dev
ARG GIT_SHA=local
ARG FAULT_ERROR_RATE=0
ARG FAULT_LATENCY=0s
ENV APP_VERSION=${APP_VERSION} GIT_SHA=${GIT_SHA} FAULT_ERROR_RATE=${FAULT_ERROR_RATE} FAULT_LATENCY=${FAULT_LATENCY}
COPY --from=build /out/beacon /out/loadgen /
USER 65532:65532
EXPOSE 8080
LABEL org.opencontainers.image.source="https://github.com/AbdulWahabTanveer/zero-downtime-releases" \
      org.opencontainers.image.description="beacon: a tiny HTTP service for demonstrating canary and blue-green releases" \
      org.opencontainers.image.licenses="MIT"
ENTRYPOINT ["/beacon"]
