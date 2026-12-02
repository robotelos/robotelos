# Harness deployment

The harness is the same gRPC service on every transport. This directory holds
the plain-Kubernetes packaging.

- `Dockerfile` builds `harness/cmd/harness` from the workspace into a distroless, non-root image.
- `k8s/harness.yaml` runs one replica and a ClusterIP Service on port 9090.
  Readiness and liveness probe `/readyz` and `/healthz` on port 8081.

Status: the image and manifests are written but have not been built, applied,
or run. The conformance suite runs the same binary as a separate process over
TCP (`harness/conformance`), which is the process a pod runs.
