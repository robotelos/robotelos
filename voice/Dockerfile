# Voice gateway: builds with cgo (libopus, libsoxr) and runs on a small Debian.
# Build context is the repository root:  docker build -f voice/Dockerfile -t robotelos-voice-gateway .
FROM golang:1.27-bookworm@sha256:ce59b41415e2524ae99926fe1f37ce48ba8c194dcbd2a56a65436cdcefa2bd34 AS build
ENV GOTOOLCHAIN=auto CGO_ENABLED=1
RUN apt-get update && apt-get install -y --no-install-recommends libopus-dev libopusfile-dev libsoxr-dev pkg-config gcc && rm -rf /var/lib/apt/lists/*
WORKDIR /src
COPY . .
RUN go build -mod=readonly -tags voice_native -trimpath -o /out/voice-gateway ./voice/cmd/voice-gateway

FROM debian:bookworm-slim@sha256:e67eeead736ff7bbe258ef088bff683635c561b1fcfefad0806c1df4ab49ce0e
RUN apt-get update && apt-get install -y --no-install-recommends ca-certificates libopus0 libopusfile0 libsoxr0 && rm -rf /var/lib/apt/lists/* \
 && useradd --system --uid 10001 gateway
COPY --from=build /out/voice-gateway /usr/local/bin/voice-gateway
USER gateway
ENV LISTEN=:8090
EXPOSE 8090
ENTRYPOINT ["/usr/local/bin/voice-gateway"]
