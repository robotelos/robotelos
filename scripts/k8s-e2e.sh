#!/usr/bin/env bash
# SPDX-FileCopyrightText: 2026 Robotelos contributors
# SPDX-License-Identifier: Apache-2.0
#
# Prepares (up) or removes (down) the local kind clusters used by the Kubernetes end-to-end
# tests. There are two, standing for the two fleet classes of the control plane:
#
#   robotelos-nonprod   serves the dev and stg environments
#   robotelos-prod      serves the prod environment
#
# The control plane, the fleet agents and PostgreSQL run on the host; the operator and the stub
# runtime run in each cluster.
#
#   scripts/k8s-e2e.sh up [cluster...]    create the clusters (both by default), load images,
#                                         install CRD, RBAC and operator into each
#   scripts/k8s-e2e.sh down [cluster...]  delete them
#   scripts/k8s-e2e.sh chaos [cluster]    install Chaos Mesh into one cluster (robotelos-nonprod by default)
#   scripts/k8s-e2e.sh env                print the environment variables the tests read
set -euo pipefail

default_clusters=(robotelos-nonprod robotelos-prod)
root="$(cd "$(dirname "$0")/.." && pwd)"
arch="$(go env GOARCH)"
cmd="${1:-}"
shift || true
clusters=("$@")
if [ "${#clusters[@]}" -eq 0 ]; then clusters=("${default_clusters[@]}"); fi

need() { command -v "$1" >/dev/null || { echo "missing required tool: $1" >&2; exit 1; }; }

# build_image compiles a static linux binary and wraps it in an image; it is loaded into each cluster.
build_image() { # name, package, build directory (the package is relative to it)
  local name="$1" pkg="$2" dir="$3" out="${root}/operator/.e2e-build"
  mkdir -p "${out}"
  (cd "${dir}" && CGO_ENABLED=0 GOOS=linux GOARCH="${arch}" go build -trimpath -o "${out}/${name}" "${pkg}")
  docker build -q -f "${root}/operator/Dockerfile.e2e" --build-arg "BIN=.e2e-build/${name}" -t "${name}:e2e" "${root}/operator" >/dev/null
}

install_into() { # cluster
  local cluster="$1" context="kind-$1"
  if ! kind get clusters | grep -qx "${cluster}"; then
    kind create cluster --name "${cluster}" --wait 120s
  fi
  kind load docker-image robotelos-runtime-operator:e2e robotelos-stub-runtime:e2e robotelos-fleet-agent:e2e --name "${cluster}" >/dev/null
  kubectl --context "${context}" apply -f "${root}/operator/config/crd" >/dev/null
  kubectl --context "${context}" wait --for=condition=Established --timeout=60s crd/agentruntimepools.runtime.robotelos.io >/dev/null
  kubectl --context "${context}" apply -f "${root}/operator/config/e2e/operator.yaml" >/dev/null
  kubectl --context "${context}" apply -f "${root}/operator/config/rbac/role.yaml" >/dev/null
  # The operator image can change between runs under the same tag.
  kubectl --context "${context}" -n robotelos rollout restart deployment/robotelos-runtime-operator >/dev/null
  kubectl --context "${context}" -n robotelos rollout status deployment/robotelos-runtime-operator --timeout=120s
}

case "${cmd}" in
up)
  need kind; need kubectl; need docker; need go
  # `kind create cluster` makes the new cluster the current kubectl context. Leave the user's context as it was:
  # the tests and this script always name the context they use.
  previous="$(kubectl config current-context 2>/dev/null || true)"
  trap 'if [ -n "${previous}" ]; then kubectl config use-context "${previous}" >/dev/null 2>&1 || true; fi' EXIT
  build_image robotelos-runtime-operator ./cmd/robotelos-operator "${root}"
  build_image robotelos-stub-runtime ./test/stubruntime "${root}/operator"
  build_image robotelos-fleet-agent ./cmd/robotelos-fleet-agent "${root}"
  for c in "${clusters[@]}"; do install_into "${c}"; done
  "$0" env
  ;;
down)
  need kind
  for c in "${clusters[@]}"; do kind delete cluster --name "${c}"; done
  ;;
chaos)
  # Chaos Mesh (Apache-2.0, CNCF) from its official chart. The dashboard is not installed, and the
  # daemon is told where kind's containerd socket is. Images come from ghcr.io/chaos-mesh.
  need helm; need kubectl; need kind
  cluster="${1:-${CHAOS_CLUSTER:-robotelos-nonprod}}"
  context="kind-${cluster}"
  helm repo add chaos-mesh https://charts.chaos-mesh.org >/dev/null 2>&1 || true
  helm repo update chaos-mesh >/dev/null
  helm upgrade --install chaos-mesh chaos-mesh/chaos-mesh --version "${CHAOS_MESH_VERSION:-2.8.8}" \
    --kube-context "${context}" --namespace chaos-mesh --create-namespace \
    --set dashboard.create=false --set chaosDaemon.runtime=containerd \
    --set chaosDaemon.socketPath=/run/containerd/containerd.sock --wait --timeout 8m
  kubectl --context "${context}" -n chaos-mesh get pods
  ;;
env)
  echo "export ROBOTELOS_K8S_CONTEXT=kind-robotelos-nonprod ROBOTELOS_K8S_CONTEXT_NONPROD=kind-robotelos-nonprod ROBOTELOS_K8S_CONTEXT_PROD=kind-robotelos-prod"
  ;;
*)
  echo "usage: $0 up|down|env [cluster...]" >&2
  exit 2
  ;;
esac
