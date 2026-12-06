# web-embed spike

Throwaway proof of concept for issue #174 (Node-free web console). It is not
production code. It is a separate Go module, so CI and `make check` do not
build or test it.

It shows that a single Go binary can serve an embedded single-page-app build
(`embed.FS`) with SPA deep-link fallback, long-lived cache headers for hashed
assets, a same-origin-checked `/api/` reverse proxy, SSE passthrough and
graceful shutdown. The `dist/` directory is a stub, not the real console.

Run the tests and the measurements from this directory:

```
GOWORK=off go test ./...   # GOWORK=off only if a go.work outside the repo shadows this module
GOWORK=off go test -run 'TestMeasure' -v -measure ./...
```

Flags of the binary: `-listen` (default `127.0.0.1:8080`) and `-backend`
(default `http://127.0.0.1:9090`).
