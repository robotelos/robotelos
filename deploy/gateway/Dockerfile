FROM golang:1.27@sha256:6c84d962396dfb090cedb41e7ec9e9f979888641bb159a317a2bcb11c4f99bd5 AS build
WORKDIR /src
COPY . .
RUN CGO_ENABLED=0 go build -trimpath -o /out/dataplane ./cmd/robotelos-data-plane \
    && CGO_ENABLED=0 go build -trimpath -o /out/migrate ./cmd/robotelos-migrate
# Third-party license texts and NOTICE files of what is linked into the binaries,
# shipped in the image under /licenses (MIT, BSD and Apache-2.0 require them).
RUN go install github.com/google/go-licenses/v2@v2.0.1 \
    && go-licenses save ./cmd/robotelos-data-plane ./cmd/robotelos-migrate --save_path /out/licenses/third-party --ignore github.com/robotelos/robotelos \
    && cp LICENSE /out/licenses/LICENSE

FROM gcr.io/distroless/static-debian12:nonroot@sha256:afa5c872c891853ca7fcf1f12c3edb23f7eeef36189728842dd51042ff57f7ab
COPY --from=build /out/dataplane /dataplane
COPY --from=build /out/migrate /migrate
COPY db/migrations /migrations/engine
COPY db/control/migrations /migrations/control
COPY --from=build /out/licenses /licenses
EXPOSE 8787 8788
USER nonroot:nonroot
# a path list: the engine's chain and the control plane's, for one database
ENV ROBOTELOS_MIGRATIONS_DIR=/migrations/engine:/migrations/control
# One data plane binary with roles (docs/adr/0011): this image serves the conversation protocol.
ENV ROBOTELOS_DATAPLANE_ROLES=gateway
ENTRYPOINT ["/dataplane"]
