# Voice gateway: builds with cgo (libopus, libsoxr) and runs on a small Debian.
# Build context is the repository root:  docker build -f voice/Dockerfile -t robotelos-voice-gateway .
FROM golang:1.27-bookworm@sha256:d545147393d9f53226bb60624f0f53a6173493c9d3eb456ec800e15b9152036e AS build
ENV GOTOOLCHAIN=auto CGO_ENABLED=1
RUN apt-get update && apt-get install -y --no-install-recommends libopus-dev libopusfile-dev libsoxr-dev pkg-config gcc && rm -rf /var/lib/apt/lists/*
# Version stamps (ADR 0037), set with --build-arg. Empty means unstamped: --version reports the build-information fallback.
ARG VERSION=
ARG COMMIT=
ARG TREE_STATE=
ARG DATE=
WORKDIR /src
COPY . .
RUN go build -mod=readonly -tags voice_native -trimpath -ldflags "-X github.com/robotelos/robotelos/internal/version.Version=${VERSION} -X github.com/robotelos/robotelos/internal/version.Commit=${COMMIT} -X github.com/robotelos/robotelos/internal/version.TreeState=${TREE_STATE} -X github.com/robotelos/robotelos/internal/version.Date=${DATE}" -o /out/voice-gateway ./cmd/voice-gateway

FROM debian:bookworm-slim@sha256:8fc23199a66929a35c183c2592c022cd5a99f07fd512fc0e1b9cee4b7329fe2c
RUN apt-get update && apt-get install -y --no-install-recommends ca-certificates libopus0 libopusfile0 libsoxr0 && rm -rf /var/lib/apt/lists/* \
 && useradd --system --uid 10001 gateway
COPY --from=build /out/voice-gateway /usr/local/bin/voice-gateway
USER gateway
ENV ROBOTELOS_VOICE_LISTEN=:8090
EXPOSE 8090
ENTRYPOINT ["/usr/local/bin/voice-gateway"]
