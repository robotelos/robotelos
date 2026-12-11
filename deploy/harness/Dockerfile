# Harness container image: the gRPC harness process with HTTP probes.
# Not built or run in CI yet; see deploy/harness/README.md.
FROM golang:1.27.5@sha256:136941523eae697a27517a6ecc060bdb3638096779dc6159a0760eb4f784a0cd AS build
WORKDIR /src
COPY . .
RUN CGO_ENABLED=0 go build -trimpath -o /out/harness ./harness/cmd/harness
# Third-party license texts and NOTICE files of what is linked into the binaries,
# shipped in the image under /licenses (MIT, BSD and Apache-2.0 require them).
RUN go install github.com/google/go-licenses/v2@v2.0.1 \
    && go-licenses save ./harness/cmd/harness --save_path /out/licenses/third-party --ignore github.com/robotelos/robotelos \
    && cp LICENSE /out/licenses/LICENSE

FROM gcr.io/distroless/static-debian12:nonroot@sha256:afa5c872c891853ca7fcf1f12c3edb23f7eeef36189728842dd51042ff57f7ab
COPY --from=build /out/harness /harness
COPY --from=build /out/licenses /licenses
EXPOSE 9090 8081
ENV HARNESS_GRPC_ADDR=:9090 HARNESS_HTTP_ADDR=:8081
USER nonroot:nonroot
ENTRYPOINT ["/harness"]
