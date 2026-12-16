# Voice gateway: builds with cgo (libopus, libsoxr) and runs on a small Debian.
# Build context is the repository root:  docker build -f voice/Dockerfile -t robotelos-voice-gateway .
FROM golang:1.25-bookworm@sha256:3b4a11519ad929d1e1d261a12cff056f0c85b735253d7d861346b9c6f8b36437 AS build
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

FROM debian:bookworm-slim@sha256:e67eeead736ff7bbe258ef088bff683635c561b1fcfefad0806c1df4ab49ce0e
RUN apt-get update && apt-get install -y --no-install-recommends ca-certificates libopus0 libopusfile0 libsoxr0 && rm -rf /var/lib/apt/lists/* \
 && useradd --system --uid 10001 gateway
COPY --from=build /out/voice-gateway /usr/local/bin/voice-gateway
USER gateway
ENV ROBOTELOS_VOICE_LISTEN=:8090
EXPOSE 8090
ENTRYPOINT ["/usr/local/bin/voice-gateway"]
