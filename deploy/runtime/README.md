# Runtime deployment example

The Dockerfile builds both Runtime entry points into one small image. Deploy
Control Plane and Data Plane as separate processes by overriding the command in
the workload. They share the Runtime module and can be co-located for local
development.

This is a packaging example only. The current processes expose liveness
probes; they do not yet connect to durable persistence, a scheduler, or a
production authentication service.

Build from the repository root:

```sh
docker build -f deploy/runtime/Dockerfile -t robotelos-runtime:dev .
```
