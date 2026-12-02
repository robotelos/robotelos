FROM golang:1.27 AS build
WORKDIR /src
COPY . .
RUN CGO_ENABLED=0 go build -trimpath -o /out/controlplane ./cmd/robotelos-control-plane \
    && CGO_ENABLED=0 go build -trimpath -o /out/dataplane ./cmd/robotelos-data-plane \
    && CGO_ENABLED=0 go build -trimpath -o /out/migrate ./runtime/cmd/migrate \
    && CGO_ENABLED=0 go build -trimpath -o /out/mcp ./cmd/robotelos-mcp-server
# Third-party license texts and NOTICE files of what is linked into the binaries,
# shipped in the image under /licenses (MIT, BSD and Apache-2.0 require them).
RUN go install github.com/google/go-licenses/v2@v2.0.1 \
    && go-licenses save ./cmd/robotelos-control-plane ./cmd/robotelos-data-plane ./cmd/robotelos-mcp-server --save_path /out/licenses/third-party --ignore github.com/robotelos/robotelos \
    && cp LICENSE /out/licenses/LICENSE

FROM gcr.io/distroless/static-debian12:nonroot
COPY --from=build /out/controlplane /controlplane
COPY --from=build /out/dataplane /dataplane
COPY --from=build /out/migrate /migrate
COPY --from=build /out/mcp /mcp
# The SQL the migrate command applies: ROBOTELOS_MIGRATIONS_DIR=/migrations/app:/migrations/control
COPY db/migrations /migrations/app
COPY db/control/migrations /migrations/control
# The data database's chain is applied alone (ROBOTELOS_MIGRATIONS_DIR=/migrations/data): it shares version numbers
# with the control plane's chain, so the two cannot be combined.
COPY db/data/migrations /migrations/data
COPY --from=build /out/licenses /licenses
EXPOSE 8080
USER nonroot:nonroot
ENTRYPOINT ["/controlplane"]
