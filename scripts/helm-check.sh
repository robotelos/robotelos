#!/usr/bin/env bash
# SPDX-FileCopyrightText: 2026 Robotelos contributors
# SPDX-License-Identifier: Apache-2.0
#
# Checks the two Helm charts without a cluster: lint, schema validation of what they render
# (kubeconform), the separation of the control plane and the data plane, and that the chart's CRD is
# the operator's. Needs helm and kubeconform (brew install helm kubeconform).
set -euo pipefail
root="$(cd "$(dirname "$0")/.." && pwd)"
control="${root}/deploy/helm/robotelos-control"
data="${root}/deploy/helm/robotelos-data"
fail() { echo "FAIL: $*" >&2; exit 1; }
pass() { echo "ok:   $*"; }
for t in helm kubeconform; do command -v "$t" >/dev/null || fail "missing required tool: $t"; done

control_args=(--namespace robotelos-control --set "fleetEndpoint.hosts={172.18.0.2}" --set fleets[0].name=nonprod --set fleets[0].class=nonprod --set fleets[0].credentialHash=00)
data_args=(--namespace robotelos-data --set controlPlane.address=172.18.0.2:30443)
c="$(helm template robotelos-control "${control}" "${control_args[@]}")"
d="$(helm template robotelos-data "${data}" "${data_args[@]}")"

helm lint "${control}" >/dev/null && pass "robotelos-control lints"
helm lint "${data}" "${data_args[@]}" >/dev/null && pass "robotelos-data lints"

# The CRD is a custom resource that kubeconform has no schema for, and the charts render none of their own.
printf '%s\n---\n%s\n' "${c}" "${d}" | kubeconform -strict -summary -ignore-missing-schemas - >/dev/null && pass "everything the charts render is valid Kubernetes"

has() { grep -qE "$2" <<<"$1"; }
pkgdir="$(mktemp -d)"; trap 'rm -rf "${pkgdir}"' EXIT
# The images a render names, one per line, without quotes.
images_of() { grep -E '^[[:space:]]*(- )?image:' <<<"$1" | sed -E 's/^[[:space:]]*(- )?image:[[:space:]]*//; s/^"//; s/"$//' || true; }
# What the charts own is released under one registry (ADR 0037): every image of a render is a pinned third-party image
# or lives under the registry; none is untagged, tagged dev, e2e or latest (exact words: 0.0.0-dev is the placeholder
# tag of an unpackaged chart), and none is started with a command that assumes the old combined image.
check_images() { # label, rendered, registry, tag ("" for any) -> exits through fail
  local label="$1" out="$2" reg="$3" tag="$4" img name t owned=0
  while IFS= read -r img; do
    [ -n "${img}" ] || continue
    case "${img}" in postgres:*|quay.io/keycloak/keycloak:*|grafana/alloy:*) continue;; esac
    case "${img}" in "${reg}/"*) ;; *) fail "${label}: the image ${img} is not under ${reg}/";; esac
    owned=$((owned + 1))
    name="${img##*/}"
    case "${name}" in *@sha256:*) continue;; esac
    case "${name}" in *:*) ;; *) fail "${label}: the image ${img} has no tag";; esac
    t="${name#*:}"
    case "${t}" in dev|e2e|latest) fail "${label}: the image ${img} has the tag ${t}";; esac
    [ -z "${tag}" ] || [ "${t}" = "${tag}" ] || fail "${label}: the image ${img} has not the tag ${tag}"
  done <<<"$(images_of "${out}")"
  [ "${owned}" -gt 0 ] || fail "${label}: no image of the release registry"
  has "${out}" 'command: \[/(migrate|dataplane|controlplane|mcp)\]' && fail "${label}: a command assumes the old combined image"
  return 0
}
# The checker itself: it must reject what it claims to reject.
for bad in 'ghcr.io/robotelos/robotelos-x' 'ghcr.io/robotelos/robotelos-x:dev' 'ghcr.io/robotelos/robotelos-x:e2e' \
  'ghcr.io/robotelos/robotelos-x:latest' 'robotelos/robotelos-x:1.0.0' 'robotelos-x:dev'; do
  (check_images self "        - image: \"${bad}\"" ghcr.io/robotelos "") >/dev/null 2>&1 && fail "the image check accepts ${bad}"
done
(check_images self '        - image: "ghcr.io/robotelos/robotelos-x:0.0.0-dev"' ghcr.io/robotelos "0.0.0-dev") >/dev/null 2>&1 || fail "the image check rejects the placeholder tag 0.0.0-dev"
(check_images self '        - image: "ghcr.io/robotelos/robotelos-x:1.0.0"
          command: [/migrate]' ghcr.io/robotelos "") >/dev/null 2>&1 && fail "the image check accepts an old command override"
for name in robotelos-fleet-agent robotelos-runtime-operator AgentRuntimePool; do
  has "${c}" "${name}" && fail "the control plane chart renders ${name}"
done
pass "the control plane chart renders no operator and no fleet agent"
for name in robotelos-postgres robotelos-controlplane robotelos-keycloak robotelos-ui robotelos-database; do
  has "${d}" "${name}" && fail "the data plane chart renders ${name}"
done
pass "the data plane chart renders no control plane part"
has "${c}${d}" '^kind: (ClusterRole|ClusterRoleBinding)$' && fail "a chart renders a cluster-wide role"
pass "no cluster-wide role or binding"
bad="$(grep -hE '^  namespace: ' <<<"${d}" | grep -v 'robotelos-data' || true)"
[ -z "${bad}" ] || fail "the data plane chart names another namespace: ${bad}"
pass "the data plane chart names no namespace but its own"
has "${d}" 'kind: Secret' && fail "the data plane chart renders a Secret: fleet credentials are created outside it"
pass "the data plane chart holds no secret"
has "${c}" 'credential:' && fail "the control plane chart renders a fleet credential"
pass "the control plane chart holds no fleet credential, only its hash"
helm template x "${data}" >/dev/null 2>&1 && fail "the data plane chart renders without a control plane address"
pass "the data plane chart refuses to render without the control plane's address"
has "${c}" 'nodePort: 30443' || fail "the fleet endpoint is not exposed"
pass "the fleet endpoint is exposed on its own service"
cmp -s "${root}/operator/config/crd/runtime.robotelos.io_agentruntimepools.yaml" "${data}/crds/runtime.robotelos.io_agentruntimepools.yaml" || fail "the chart's CRD differs from operator/config/crd; copy it"
pass "the chart's CRD is the operator's CRD"
cmp -s "${root}/deploy/dev/keycloak/robotelos-realm.json" "${control}/files/robotelos-realm.json" || fail "the chart's realm differs from deploy/dev/keycloak; copy it"
pass "the chart's development realm is deploy/dev/keycloak's"
# The control plane takes the credential key and the store directory together or not at all, and its file
# store runs only with ROBOTELOS_ENVIRONMENT=development or test. The store has to survive a restart.
store="$(helm template robotelos-control "${control}" "${control_args[@]}" --set secretStore.dev=true)"
for want in 'name: ROBOTELOS_WEB_CREDENTIAL_KEY_FILE' 'name: ROBOTELOS_WEB_SECRET_STORE_DIR, value: /var/lib/robotelos/secrets' \
  'name: ROBOTELOS_ENVIRONMENT, value: development' 'mountPath: /var/lib/robotelos/secrets' \
  '^kind: PersistentVolumeClaim' 'claimName: robotelos-secret-store' 'type: Recreate' 'fsGroup: 65532'; do
  has "${store}" "${want}" || fail "the development secret store is incomplete: no ${want}"
done
pass "the development secret store has its key, directory, environment and volume"
# The CronJob of the development fleet grants (database.dev) sets ROBOTELOS_ENVIRONMENT for itself; it is not the store's.
store="$(helm template robotelos-control "${control}" "${control_args[@]}" --set secretStore.dev=false --set webAPI.nodePortEnabled=false |
  awk '/^---/{f=0} /^kind: CronJob$/{f=1} !f')"
for not in ROBOTELOS_WEB_CREDENTIAL_KEY_FILE ROBOTELOS_WEB_SECRET_STORE_DIR ROBOTELOS_ENVIRONMENT robotelos-secret-store; do
  has "${store}" "${not}" && fail "secretStore.dev=false still renders ${not}"
done
pass "without the development secret store the control plane gets none of its settings"
# The CLI and the MCP server talk to the Control API over gRPC, with TLS because bearer tokens travel on it; the
# CLI writes credentials over the web port. Both need a way in from outside the cluster.
api="$(helm template robotelos-control "${control}" "${control_args[@]}")"
for want in 'name: ROBOTELOS_API_GRPC_ADDR, value: ":8444"' 'name: ROBOTELOS_API_OIDC_AUDIENCE, value: robotelos-api' \
  'name: ROBOTELOS_API_GRPC_TLS_CERT_FILE' 'name: ROBOTELOS_API_GRPC_TLS_KEY_FILE' 'name: robotelos-api-tls' \
  'nodePort: 30444' 'port: 8444, protocol: TCP' 'nodePort: 30090' 'port: 8090, protocol: TCP'; do
  has "${api}" "${want}" || fail "the Control API is not reachable: no ${want}"
done
pass "the Control API is served with TLS and, with the web port, reachable from outside"
api="$(helm template robotelos-control "${control}" "${control_args[@]}" --set controlAPI.enabled=false --set webAPI.nodePortEnabled=false --set mcp.enabled=false)"
for not in ROBOTELOS_API_ robotelos-api-tls 'nodePort: 30444' 'nodePort: 30090' 'port: 8444' 'port: 8090, protocol: TCP'; do
  has "${api}" "${not}" && fail "with both switches off the chart still renders ${not}"
done
pass "with both switches off neither the Control API nor the web port is exposed"
api="$(helm template robotelos-control "${control}" "${control_args[@]}" --set controlAPI.existingTLSSecret=my-api-tls)"
has "${api}" 'secretName: my-api-tls' || fail "controlAPI.existingTLSSecret is not mounted"
has "${api}" 'name: robotelos-api-tls' && fail "the chart makes a certificate although one is given"
pass "a given certificate replaces the generated one"
# The web port is cleartext and for development: a chart told that this is no development installation
# (no development secret store) must not expose it.
helm template robotelos-control "${control}" "${control_args[@]}" --set secretStore.dev=false >/dev/null 2>&1 && fail "the cleartext web port is exposed without the development secret store"
pass "without the development secret store the chart refuses to expose the web port"
# The management MCP server, for Claude and other MCP clients: in the runtime image, served with TLS, calling the
# Control API with TLS. Its clients need the realm's scopes, listed beside Keycloak's own (a realm file that names
# any client scope has to name all of them).
mcp="$(helm template robotelos-control "${control}" "${control_args[@]}")"
for want in 'image: "?ghcr.io/robotelos/robotelos-mcp-server:0.0.0-dev"?' 'name: ROBOTELOS_MCP_PUBLIC_URL, value: "https://127.0.0.1:8791"' \
  'name: ROBOTELOS_MCP_TLS_CERT_FILE' 'name: ROBOTELOS_MCP_API_ADDR, value: "robotelos-control-api:8444"' \
  'name: ROBOTELOS_MCP_API_CA_FILE' 'name: robotelos-mcp-tls' 'nodePort: 30791' 'port: 8791, protocol: TCP'; do
  has "${mcp}" "${want}" || fail "the MCP server is incomplete: no ${want}"
done
pass "the MCP server is served with TLS and reachable from outside"
mcp="$(helm template robotelos-control "${control}" "${control_args[@]}" --set mcp.enabled=false)"
for not in ROBOTELOS_MCP_ robotelos-mcp 'nodePort: 30791' 'port: 8791'; do
  has "${mcp}" "${not}" && fail "mcp.enabled=false still renders ${not}"
done
pass "mcp.enabled=false renders nothing of the MCP server"
mcp="$(helm template robotelos-control "${control}" "${control_args[@]}" --set controlAPI.enabled=false 2>&1 || true)"
has "${mcp}" 'the MCP server needs the Control API' || fail "the MCP server renders without the Control API"
pass "the MCP server refuses to render without the Control API"
grep -q 'id: robotelos-mcp-server' "${root}/.goreleaser.yaml" || fail "the release builds no MCP server image"
grep -q 'build/licenses/robotelos-mcp-server' "${root}/.goreleaser.yaml" || fail "the release ships no licences for the MCP server"
pass "the release builds the MCP server image with its licences"
for scope in '"basic"' '"robotelos-api"' '"mcp:read"' '"mcp:write"' '"Trusted Hosts"'; do
  grep -q "\"name\": ${scope}" "${control}/files/robotelos-realm.json" || fail "the development realm has no ${scope}"
done
pass "the development realm has Keycloak's scopes, the MCP scopes and the registration policy"
# Chat: the control plane signs conversation tokens with its own key and publishes the public half; the gateway
# of a data plane verifies them with it, on a database of its own, and only the UI reaches the gateway.
web="$(helm template robotelos-control "${control}" "${control_args[@]}" --set ui.enabled=true --set ui.gatewayURL=http://robotelos-gateway.robotelos-data.svc:8787 \
  --set ui.gatewayEnvironment=dev --set ui.gatewayFleetID=6f1c2b9e-3a1d-4c55-9d0e-1a2b3c4d5e6f)"
for want in 'name: ROBOTELOS_WEB_PROTOCOL_JWT_KEY_FILE' 'name: robotelos-token-signing' \
  'name: ROBOTELOS_PROTOCOL_URL, value: "http://robotelos-gateway.robotelos-data.svc:8787"' 'name: ROBOTELOS_PROTOCOL_ENVIRONMENT, value: "dev"' 'name: ROBOTELOS_PROTOCOL_FLEET_ID, value: "6f1c2b9e-3a1d-4c55-9d0e-1a2b3c4d5e6f"' 'kubernetes.io/metadata.name: robotelos-data'; do
  has "${web}" "${want}" || fail "the control plane is not ready for chat: no ${want}"
done
has "${web}" 'name: ROBOTELOS_WEB_PROTOCOL_JWT_SECRET_FILE' && fail "conversation tokens are still signed with a shared secret"
for missing in "--set ui.gatewayFleetID=6f1c2b9e-3a1d-4c55-9d0e-1a2b3c4d5e6f" "--set ui.gatewayEnvironment=dev" "--set ui.gatewayEnvironment=local --set ui.gatewayFleetID=6f1c2b9e-3a1d-4c55-9d0e-1a2b3c4d5e6f"; do
  # shellcheck disable=SC2086 # the options are split on purpose
  helm template x "${control}" "${control_args[@]}" --set ui.enabled=true --set ui.gatewayURL=http://gw:8787 ${missing} >/dev/null 2>&1 \
    && fail "the UI renders with a gateway but without its environment and fleet (${missing})"
done
pass "the control plane signs conversation tokens with a key, and the UI knows the gateway"
signing="$(helm template robotelos-control "${control}" "${control_args[@]}" -s templates/secrets.yaml | awk '/name: robotelos-token-signing/{f=1} f && /signing-key:/{print $2; exit}')"
printf '%s' "${signing}" | base64 -d | openssl ec -noout -text 2>/dev/null | grep -q 'prime256v1' \
  || fail "the signing key is not a PEM ECDSA P-256 private key, which the control plane requires"
pass "the generated signing key is an ECDSA P-256 key"

gw_fleet=6f1c2b9e-3a1d-4c55-9d0e-1a2b3c4d5e6f
gw_args=("${data_args[@]}" --set gateway.enabled=true --set gateway.jwksURL=http://robotelos-controlplane.robotelos-control.svc:8090/.well-known/jwks.json \
  --set gateway.environment=dev --set gateway.fleetID="${gw_fleet}")
gw="$(helm template robotelos-data "${data}" "${gw_args[@]}")"

# Login and wait steps (issue #425). The arguments of a process are readable by every user of its node, its environment
# by its own user only. So no init container that creates a login or waits for one carries a password, a psql
# -v *_password variable or a database URL on its command line: each runs robotelos-migrate (roles or wait) from the
# migrate image, with the URL and the passwords in its environment, under a hardened security context. Every problem is
# listed before the check fails.
login_problems=()
login_problem() { login_problems+=("$*"); }
init_container() { # name, rendered -> the lines of that init container
  awk -v n="        - name: $1" '$0 == n {f=1; print; next} f && (/^        - name: / || /^      [^ ]/) {f=0} f' <<<"$2"
}
args_of() { # container lines -> its args, space-separated, in either YAML style
  awk '/^          args: \[/ {s=$0; sub(/^          args: \[/, "", s); sub(/\]$/, "", s); gsub(/, /, " ", s); print s; done=1; exit}
    /^          args:$/ {f=1; next}
    f && /^            - / {s=$0; sub(/^            - /, "", s); a = a (a == "" ? "" : " ") s; next}
    f {print a; done=1; exit}
    END {if (f && !done) print a}' <<<"$1"
}
check_login_step() { # label, rendered, container, wanted args, wanted environment variables...
  local label="$1" out="$2" name="$3" want_args="$4" block got e sec; shift 4
  block="$(init_container "${name}" "${out}")"
  [ -n "${block}" ] || { login_problem "${label}: no init container ${name}"; return 0; }
  has "${block}" '^          image: "?ghcr\.io/robotelos/robotelos-migrate:' || login_problem "${label}: ${name} does not run the migrate image"
  has "${block}" '^          command:' && login_problem "${label}: ${name} sets a command; the migrate image's entrypoint is the binary"
  has "${block}" 'psql|pg_isready|password=|_password|PASSWORD"|\$\{?[A-Z_]*(URL|PASSWORD)|postgres://' \
    && login_problem "${label}: ${name} passes a password, a psql password variable or a URL on its command line"
  got="$(args_of "${block}")"
  [ "${got}" = "${want_args}" ] || login_problem "${label}: ${name} runs '${got}', not '${want_args}'"
  has "${block}" '^            - name: ROBOTELOS_DATABASE_URL$' || login_problem "${label}: ${name} has no ROBOTELOS_DATABASE_URL"
  for e in "$@"; do
    grep -A1 -E "^            - name: ${e}$" <<<"${block}" | grep -qE 'valueFrom: \{secretKeyRef: ' \
      || login_problem "${label}: ${name} does not read ${e} from a secret"
  done
  sec="$(awk '/^          securityContext:$/{f=1;next} f && /^          [^ ]/{f=0} f' <<<"${block}")"
  for want in '^            readOnlyRootFilesystem: true$' '^            allowPrivilegeEscalation: false$' '^            capabilities: \{drop: \[ALL\]\}$'; do
    has "${sec}" "${want}" || login_problem "${label}: ${name} lacks ${want}"
  done
  has "${sec}" 'runAsUser: (0|70)$|privileged: true|runAsNonRoot: false' && login_problem "${label}: ${name} runs as root, as the postgres user or privileged"
  return 0
}
pw=ROBOTELOS_ROLE_PASSWORD_
full_args=("${gw_args[@]}" --set engine.enabled=true --set engine.models.ollamaURL=http://ollama.example:11434 --set releaseStore.dev=true \
  --set releaseStore.revoker=true --set gateway.releasedAgents.environment=dev --set intake.enabled=true \
  --set intake.fleetID=0b4f6a2e-1c3d-4e5f-8a9b-0c1d2e3f4a5b)
check_login_step "control" "${c}" logins \
  "roles --role svc_web=robotelos_app --role svc_control=robotelos_control --role svc_fleet=robotelos_fleet" \
  "${pw}SVC_WEB" "${pw}SVC_CONTROL" "${pw}SVC_FLEET"
check_login_step "release store" "$(helm template robotelos-data "${data}" "${data_args[@]}" --set releaseStore.dev=true -s templates/fleet-agent.yaml)" writer-login \
  "roles --role robotelos_release_writer_login=robotelos_release_writer" "${pw}ROBOTELOS_RELEASE_WRITER_LOGIN"
check_login_step "revoker and intake" "$(helm template robotelos-data "${data}" "${full_args[@]}" -s templates/fleet-agent.yaml)" writer-login \
  "roles --role robotelos_release_writer_login=robotelos_release_writer --role robotelos_fleet_revoker=robotelos_secret_revoker --role robotelos_fleet_intake=robotelos_secret_intake" \
  "${pw}ROBOTELOS_RELEASE_WRITER_LOGIN" "${pw}ROBOTELOS_FLEET_REVOKER" "${pw}ROBOTELOS_FLEET_INTAKE"
check_login_step "gateway" "${gw}" logins "roles --role svc_gateway=robotelos_app --role svc_gateway_worker=robotelos_worker" \
  "${pw}SVC_GATEWAY" "${pw}SVC_GATEWAY_WORKER"
full_gw="$(helm template robotelos-data "${data}" "${full_args[@]}" -s templates/gateway.yaml)"
check_login_step "gateway with the engine" "${full_gw}" logins \
  "roles --role svc_gateway=robotelos_app --role svc_gateway_worker=robotelos_worker --role svc_engine_role=robotelos_engine" \
  "${pw}SVC_GATEWAY" "${pw}SVC_GATEWAY_WORKER" "${pw}SVC_ENGINE_ROLE"
check_login_step "released agents" "${full_gw}" wait-for-data-database "wait --wait 5m --column public.serving_releases.allowed_subject"
check_login_step "engine" "$(helm template robotelos-data "${data}" "${full_args[@]}" -s templates/engine.yaml)" wait-for-login \
  "wait --wait 5m --member-of robotelos_engine --relation robotelos_engine_runs"
check_login_step "intake" "$(helm template robotelos-data "${data}" "${full_args[@]}" -s templates/intake.yaml)" wait-for-login \
  "wait --wait 5m --member-of robotelos_secret_intake --relation fleet_secret_versions"
all_rendered="${c}
$(helm template robotelos-data "${data}" "${full_args[@]}")"
has "${all_rendered}" "(-v [a-z_]*password=)|PASSWORD :'|\\\\getenv [a-z_]*password" && login_problem "a chart still hands a password to psql"
# The fleet registration and the development fleet grants (issue #634) run robotelos-migrate as well: the owner URL, which
# carries the most privileged password, is in their environment only. No rendered psql takes a URL as an argument.
boot_hash=0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef
cboot="$(helm template robotelos-control "${control}" "${control_args[@]}" --set devFleet.enabled=true --set "devFleet.credentialHash=${boot_hash}")"
check_login_step "control bootstrap" "${cboot}" bootstrap \
  "fleets --fleet \"name=nonprod,class=nonprod,hash=00,id=\" --fleet \"name=dev,class=nonprod,hash=${boot_hash},id=\""
grants="$(awk '/^---/{f=0} /^kind: CronJob$/{f=1} f' <<<"${c}")"
if [ -z "${grants}" ]; then login_problem "database.dev=true renders no CronJob for the development fleet grants"; else
  has "${grants}" '^  name: robotelos-dev-fleet-grants$' || login_problem "the CronJob is not robotelos-dev-fleet-grants"
  has "${grants}" 'image: "?ghcr\.io/robotelos/robotelos-migrate:' || login_problem "the development fleet grants do not run the migrate image"
  has "${grants}" 'psql|command:|postgres://|"\$\{?[A-Z_]*URL' && login_problem "the development fleet grants pass a URL or run psql on their command line"
  has "${grants}" '^ +args: \[dev-grants\]$' || login_problem "the development fleet grants do not run 'dev-grants'"
  grep -A1 -E '^ +- name: ROBOTELOS_DATABASE_URL$' <<<"${grants}" | grep -qE 'valueFrom: \{secretKeyRef: \{name: [a-z-]+, key: owner-url\}\}' \
    || login_problem "the development fleet grants do not read ROBOTELOS_DATABASE_URL from the owner-url secret key"
  has "${grants}" '[-] \{name: ROBOTELOS_ENVIRONMENT, value: development\}' || login_problem "the development fleet grants do not set ROBOTELOS_ENVIRONMENT=development"
  for want in 'runAsNonRoot: true$' 'runAsUser: 65532$' 'runAsGroup: 65532$' 'readOnlyRootFilesystem: true$' 'allowPrivilegeEscalation: false$' 'capabilities: \{drop: \[ALL\]\}$'; do
    has "${grants}" "${want}" || login_problem "the development fleet grants lack ${want}"
  done
fi
helm template x "${control}" "${control_args[@]}" --set database.dev=false --set database.existingSecret=db | grep -q '^kind: CronJob$' \
  && login_problem "database.dev=false still renders the development fleet grants"
has "${all_rendered}
${cboot}" 'psql[^#]*("?\$\{?[A-Z_]*URL|postgres://)' && login_problem "a chart passes a database URL to psql as an argument"
if [ "${#login_problems[@]}" -gt 0 ]; then
  printf 'FAIL: %s\n' "${login_problems[@]}" >&2
  fail "${#login_problems[@]} problems with the login and wait steps"
fi
pass "no login or wait step carries a password or a database URL on its command line"
# The migrate image's USER is nonroot:nonroot, a name the kubelet cannot check against runAsNonRoot: it refuses to start
# such a container unless a numeric runAsUser is set on the container or its pod. One line per offending container.
migrate_uid_problems() { # rendered -> kind/name: container
  awk '
    function sc(line, who) {
      if (line ~ /runAsNonRoot: true/) { if (who == "p") pnr = "true"; else cnr = "true" }
      if (line ~ /runAsNonRoot: false/) { if (who == "p") pnr = "false"; else cnr = "false" }
      if (line ~ /runAsUser: [0-9]+/) { if (who == "p") pu = 1; else cu = 1 }
    }
    function endc() { if (cn != "" && cm) { n++; nm[n] = cn; nr[n] = cnr; nu[n] = cu } cn = ""; cm = 0; cnr = ""; cu = 0; csec = 0 }
    function enddoc(  i, nonroot) {
      endc()
      for (i = 1; i <= n; i++) { nonroot = (nr[i] != "" ? nr[i] : pnr); if (nonroot == "true" && !nu[i] && !pu) print kind "/" obj ": " nm[i] }
      n = 0; pnr = ""; pu = 0; psec = 0; kind = ""; obj = ""
    }
    /^---/ { enddoc(); next }
    /^kind: / { kind = $2 }
    /^  name: / && obj == "" { obj = $2 }
    /^      [^ ]/ { endc(); psec = ($0 ~ /^      securityContext:/); if (psec) sc($0, "p"); next }
    psec && /^        [^ ]/ { sc($0, "p"); next }
    /^        - name: / { endc(); cn = $3; next }
    cn != "" && /^          [^ ]/ {
      csec = ($0 ~ /^          securityContext:/); if (csec) sc($0, "c")
      if ($0 ~ /^          image: "?[^ ]*\/robotelos-migrate[:@]/) cm = 1
      next
    }
    cn != "" && csec && /^            [^ ]/ { sc($0, "c"); next }
    END { enddoc() }' <<<"$1"
}
# The checker itself: a migrate container with runAsNonRoot and no numeric user is reported, one with a user (its own or
# the pod's) is not, and neither is another image.
uid_pod() { # pod security context lines, container security context lines, image
  printf '%s\n' '---' 'kind: Deployment' 'metadata:' '  name: x' 'spec:' '  template:' '    spec:' "$1" '      initContainers:' \
    '        - name: c' "          image: \"$3\"" '          securityContext:' "$2" '      containers:' '        - name: main' '          image: "busybox:1"'
}
mig=ghcr.io/robotelos/robotelos-migrate:1.0.0
[ "$(migrate_uid_problems "$(uid_pod '      automountServiceAccountToken: false' '            runAsNonRoot: true' "${mig}")")" = "Deployment/x: c" ] \
  || fail "the migrate user check accepts a migrate container with runAsNonRoot and no numeric runAsUser"
[ "$(migrate_uid_problems "$(uid_pod '      securityContext: {runAsNonRoot: true}' '            readOnlyRootFilesystem: true' "${mig}")")" = "Deployment/x: c" ] \
  || fail "the migrate user check accepts a pod-level runAsNonRoot without a numeric runAsUser"
[ -z "$(migrate_uid_problems "$(uid_pod '      automountServiceAccountToken: false' '            runAsNonRoot: true
            runAsUser: 65532' "${mig}")")" ] || fail "the migrate user check rejects a container with runAsUser"
[ -z "$(migrate_uid_problems "$(uid_pod '      securityContext:
        runAsUser: 65532' '            runAsNonRoot: true' "${mig}")")" ] || fail "the migrate user check rejects a pod-level runAsUser"
[ -z "$(migrate_uid_problems "$(uid_pod '      automountServiceAccountToken: false' '            runAsNonRoot: true' busybox:1)")" ] \
  || fail "the migrate user check looks at another image"
uid_problems="$(for r in "${c}" "${d}" "$(helm template robotelos-data "${data}" "${full_args[@]}")"; do migrate_uid_problems "${r}"; done)"
[ -z "${uid_problems}" ] || fail "containers of the migrate image set runAsNonRoot without a numeric runAsUser, so the kubelet refuses them:
${uid_problems}"
pass "every container of the migrate image that must run as non-root names a numeric user"
for want in 'name: robotelos-gateway' 'name: robotelos-conversation-db' 'name: ROBOTELOS_DATAPLANE_ROLES, value: gateway' \
  'name: ROBOTELOS_GATEWAY_AGENT, value: "mock"' 'name: ROBOTELOS_GATEWAY_JWT_JWKS_URL' 'name: ROBOTELOS_GATEWAY_JWT_ISSUER, value: robotelos-control' \
  'name: ROBOTELOS_GATEWAY_JWT_AUDIENCE, value: robotelos-gateway' 'name: ROBOTELOS_GATEWAY_ENVIRONMENT, value: "dev"' "name: ROBOTELOS_GATEWAY_FLEET_ID, value: \"${gw_fleet}\"" 'name: ROBOTELOS_MIGRATIONS_DIR, value: "/migrations/app:/migrations/data"' \
  'kubernetes.io/metadata.name: robotelos-control' 'app: robotelos-ui'; do
  has "${gw}" "${want}" || fail "the gateway is incomplete: no ${want}"
done
pass "the data plane chart renders the gateway, its database and the rule that admits the UI"
# A conversation token names the environment and the fleet of its gateway: the chart renders no gateway without both.
gw_refuses() { # message, helm template arguments...
  local want="$1" out; shift
  if out="$(helm template x "${data}" "$@" 2>&1)"; then fail "the gateway renders although: ${want}"; fi
  has "${out}" "${want}" || fail "the gateway is refused without the message '${want}': ${out}"
}
gw_bare=("${data_args[@]}" --set gateway.enabled=true --set gateway.jwksURL=http://cp.example/jwks.json)
gw_refuses 'gateway.environment is required' "${gw_bare[@]}" --set gateway.fleetID="${gw_fleet}"
gw_refuses 'gateway.environment is required' "${gw_bare[@]}" --set gateway.fleetID="${gw_fleet}" --set gateway.environment=local
gw_refuses 'gateway.fleetID is required' "${gw_bare[@]}" --set gateway.environment=dev
gw_refuses 'gateway.fleetID is required' "${gw_bare[@]}" --set gateway.environment=dev --set gateway.fleetID=nonprod-1
gw_refuses 'gateway.fleetID is required' "${gw_bare[@]}" --set gateway.environment=dev --set gateway.fleetID=6F1C2B9E-3A1D-4C55-9D0E-1A2B3C4D5E6F
pass "the gateway needs gateway.environment (dev, stg or prod) and gateway.fleetID (a lower-case UUID)"
has "${gw}" 'ROBOTELOS_SSE_OWNER|serviceName: robotelos-gateway-peers' && fail "an unrouted single replica has peer routing configuration"
routed_gw="$(helm template robotelos-data "${data}" "${gw_args[@]}" --set gateway.replicas=2 -s templates/gateway.yaml)"
for want in '^kind: StatefulSet$' 'replicas: 2' 'serviceName: robotelos-gateway-peers' \
  'name: ROBOTELOS_SSE_OWNER' 'fieldPath: metadata.name' 'robotelos-gateway-peers.robotelos-data.svc.cluster.local' \
  'clusterIP: None' 'podSelector: \{matchLabels: \{app: robotelos-gateway, robotelos-sse-peer: "true"'; do
  has "${routed_gw}" "${want}" || fail "two gateways lack their SSE owner route: no ${want}"
done
printf '%s' "${routed_gw}" | kubeconform -strict -summary -ignore-missing-schemas - >/dev/null || fail "the routed gateway does not render valid Kubernetes"
pass "two gateway replicas have stable SSE owner addresses"
has "${gw}" '^kind: Secret' && fail "the data plane chart renders a Secret"
for name in 'name: robotelos-postgres' 'name: robotelos-keycloak' robotelos-database; do
  has "${gw}" "${name}" && fail "the data plane chart renders ${name}"
done
helm template robotelos-data "${data}" "${gw_args[@]}" | kubeconform -strict -summary -ignore-missing-schemas - >/dev/null || fail "the gateway does not render valid Kubernetes"
pass "the gateway holds no secret and no control plane part"
for not in robotelos-gateway robotelos-conversation-db ROBOTELOS_GATEWAY_; do
  has "${d}" "${not}" && fail "gateway.enabled=false still renders ${not}"
done
pass "without gateway.enabled the data plane has no gateway"
has "${gw}" '(^|[^O])BYPASSRLS PASSWORD|LOGIN BYPASSRLS' && fail "a gateway login bypasses row level security"
pass "no gateway login bypasses row level security"
for setting in numeric_zero quoted_zero off positive; do
  case "${setting}" in
    numeric_zero) setting_args=(--set gateway.processQueueBytes=0) ;;
    quoted_zero) setting_args=(--set-string gateway.processQueueBytes=0) ;;
    off) setting_args=(--set-string gateway.processQueueBytes=off) ;;
    positive) setting_args=(--set gateway.processQueueBytes=1048576) ;;
  esac
  process_budget="$(helm template robotelos-data "${data}" "${gw_args[@]}" --set gateway.externalConfig=true --set 'gateway.envFrom[0].configMapRef.name=gateway-settings' "${setting_args[@]}")"
  has "${process_budget}" 'name: ROBOTELOS_GATEWAY_PROCESS_QUEUE_BYTES' || fail "gateway.processQueueBytes setting ${setting} did not override envFrom"
  case "${setting}" in
    positive) has "${process_budget}" 'name: ROBOTELOS_GATEWAY_PROCESS_QUEUE_BYTES, value: "1048576"' || fail "positive process queue setting is wrong" ;;
    off) has "${process_budget}" 'name: ROBOTELOS_GATEWAY_PROCESS_QUEUE_BYTES, value: "off"' || fail "off process queue setting is wrong" ;;
    *) has "${process_budget}" 'name: ROBOTELOS_GATEWAY_PROCESS_QUEUE_BYTES, value: "0"' || fail "zero process queue setting is wrong" ;;
  esac
done
pass "the gateway process queue limit accepts numeric and quoted zero, a byte cap, and off"
for setting in numeric quoted off null; do
  case "${setting}" in
    numeric) process_budget="$(helm template robotelos-data "${data}" "${gw_args[@]}" --set gateway.externalConfig=true --set 'gateway.envFrom[0].configMapRef.name=gateway-settings' -f - <<'YAML'
gateway:
  processQueueBytes: 1048576
YAML
)" ;;
    quoted) process_budget="$(helm template robotelos-data "${data}" "${gw_args[@]}" --set gateway.externalConfig=true --set 'gateway.envFrom[0].configMapRef.name=gateway-settings' -f - <<'YAML'
gateway:
  processQueueBytes: "0"
YAML
)" ;;
    off) process_budget="$(helm template robotelos-data "${data}" "${gw_args[@]}" --set gateway.externalConfig=true --set 'gateway.envFrom[0].configMapRef.name=gateway-settings' -f - <<'YAML'
gateway:
  processQueueBytes: off
YAML
)" ;;
    null) process_budget="$(helm template robotelos-data "${data}" "${gw_args[@]}" --set gateway.externalConfig=true --set 'gateway.envFrom[0].configMapRef.name=gateway-settings' -f - <<'YAML'
gateway:
  processQueueBytes: null
YAML
)" ;;
  esac
  case "${setting}" in
    numeric) has "${process_budget}" 'name: ROBOTELOS_GATEWAY_PROCESS_QUEUE_BYTES, value: "1048576"' || fail "numeric values-file byte cap is not decimal" ;;
    quoted) has "${process_budget}" 'name: ROBOTELOS_GATEWAY_PROCESS_QUEUE_BYTES, value: "0"' || fail "quoted-zero values-file setting was dropped" ;;
    off) has "${process_budget}" 'name: ROBOTELOS_GATEWAY_PROCESS_QUEUE_BYTES, value: "off"' || fail "unquoted off values-file setting was not mapped to off" ;;
    null) has "${process_budget}" 'name: ROBOTELOS_GATEWAY_PROCESS_QUEUE_BYTES' && fail "null values-file setting overrides envFrom" ;;
  esac
done
pass "gateway process queue values handle numeric, quoted zero, bare off, and null consistently"
for setting in true fractional; do
  case "${setting}" in
    true) if helm template robotelos-data "${data}" "${gw_args[@]}" -f - <<'YAML' >/dev/null 2>&1
gateway:
  processQueueBytes: true
YAML
  then fail "the gateway process queue accepts boolean true"; fi ;;
    fractional) if helm template robotelos-data "${data}" "${gw_args[@]}" -f - <<'YAML' >/dev/null 2>&1
gateway:
  processQueueBytes: 1.5
YAML
  then fail "the gateway process queue accepts a fractional byte count"; fi ;;
  esac
done
pass "gateway process queue values reject booleans and fractional byte counts"

# Canary: only a data database can serve a candidate, so with releaseStore.dev the fleet agent publishes into one
# (ADR 0013), on the development PostgreSQL. A prod fleet has that without a gateway, with an owner secret of its own.
rs_args=("${data_args[@]}" --set releaseStore.dev=true --set devDatabase.ownerSecret=my-owner-secret)
rs="$(helm template robotelos-data "${data}" "${rs_args[@]}")"
agent="$(helm template robotelos-data "${data}" "${rs_args[@]}" -s templates/fleet-agent.yaml)"
for want in 'name: ROBOTELOS_FLEET_DATA_DATABASE_URL_FILE, value: /etc/robotelos/release-db/writer-url' 'secretName: robotelos-release-db' \
  'key: writer-url' 'name: ROBOTELOS_MIGRATIONS_DIR, value: "/migrations/data"' 'image: "?ghcr.io/robotelos/robotelos-migrate:0.0.0-dev"?'; do
  has "${agent}" "${want}" || fail "the fleet agent has no data database: no ${want}"
done
has "${agent}" 'ROBOTELOS_FLEET_RELEASE_DIR' && fail "the fleet agent has both a release directory and a data database"
inits="$(awk '/^      initContainers:/{f=1;next} /^      containers:/{f=0} f && /^        - name: /{print $3}' <<<"${agent}" | tr '\n' ' ')"
[ "${inits}" = "create-database migrate writer-login " ] || fail "the fleet agent's init containers are '${inits}', not create-database, migrate, writer-login"
db="$(helm template robotelos-data "${data}" "${rs_args[@]}" -s templates/conversation-db.yaml)"
has "${db}" 'secretKeyRef: \{name: my-owner-secret, key: owner-password\}' || fail "the development database ignores devDatabase.ownerSecret"
for want in 'name: robotelos-conversation-db' \
  "SELECT 'CREATE DATABASE robotelos_data' WHERE NOT EXISTS" '\\gexec' \
  'robotelos_release_writer_login=robotelos_release_writer' 'name: ROBOTELOS_ROLE_PASSWORD_ROBOTELOS_RELEASE_WRITER_LOGIN'; do
  has "${rs}" "${want}" || fail "the development release store is incomplete: no ${want}"
done
has "${rs}" '(^|[^O])(SUPERUSER|BYPASSRLS)' && fail "the release writer login is a superuser or bypasses row level security"
has "${rs}" '^kind: Secret' && fail "the data plane chart renders a Secret"
for not in robotelos-postgres robotelos-gateway ROBOTELOS_GATEWAY_; do
  has "${rs}" "${not}" && fail "a release store without a gateway renders ${not}"
done
kubeconform -strict -summary -ignore-missing-schemas - >/dev/null <<<"${rs}" || fail "the release store does not render valid Kubernetes"
pass "with releaseStore.dev the fleet agent publishes into a development data database, without a gateway too"
# Secret revocations: off by default, nothing of the revoker login renders; on, its login, its URL file and its secret
# item do, and the login is no superuser and does not bypass row level security. It needs releaseStore.dev.
for not in robotelos_fleet_revoker ROBOTELOS_FLEET_REVOKER_DATABASE_URL_FILE revoker-url revoker-password; do
  has "${rs}" "${not}" && fail "releaseStore.revoker=false still renders ${not}"
done
rv="$(helm template robotelos-data "${data}" "${rs_args[@]}" --set releaseStore.revoker=true)"
for want in 'robotelos_fleet_revoker=robotelos_secret_revoker' 'name: ROBOTELOS_ROLE_PASSWORD_ROBOTELOS_FLEET_REVOKER' \
  'name: ROBOTELOS_FLEET_REVOKER_DATABASE_URL_FILE, value: /etc/robotelos/release-db/revoker-url' \
  '\{key: revoker-url, path: revoker-url\}' 'key: revoker-password'; do
  has "${rv}" "${want}" || fail "with releaseStore.revoker the fleet agent has no revoker login: no ${want}"
done
has "${rv}" '(^|[^O])(SUPERUSER|BYPASSRLS)' && fail "the revoker login is a superuser or bypasses row level security"
kubeconform -strict -summary -ignore-missing-schemas - >/dev/null <<<"${rv}" || fail "the revoker login does not render valid Kubernetes"
if out="$(helm template robotelos-data "${data}" "${data_args[@]}" --set releaseStore.revoker=true 2>&1)"; then fail "releaseStore.revoker renders without releaseStore.dev"; fi
has "${out}" 'releaseStore.revoker needs releaseStore.dev' || fail "releaseStore.revoker without releaseStore.dev is refused without its message: ${out}"
pass "releaseStore.revoker adds the fleet agent's own revoker login, and nothing of it renders without it"
# The local installation (scripts/k8s-install.sh) turns the revoker on, so its secret robotelos-release-db must hold
# every key the fleet agent reads from it then, and the install must pass releaseStore.revoker=true.
rv_keys="$( { grep -oE 'name: robotelos-release-db, key: [a-z-]+' <<<"${rv}" | sed -E 's/.*key: //'
  grep -E 'secretName: robotelos-release-db' <<<"${rv}" | grep -oE 'key: [a-z-]+' | sed -E 's/key: //'; } | sort -u)"
[ -n "${rv_keys}" ] || fail "the revoker render reads no key of robotelos-release-db"
install_script="${root}/scripts/k8s-install.sh"
# The script sends each Secret as a manifest on stdin (apply_secret, issue #634): a key is followed by its value in the
# call of create_release_db_secret, and no value is ever an argument of kubectl.
grep -qE -- '--from-literal' "${install_script}" && fail "scripts/k8s-install.sh puts a secret value on the kubectl command line (--from-literal)"
release_secret_fn="$(awk '/^create_release_db_secret\(\) /{f=1} f; f && /^}$/{exit}' "${install_script}")"
grep -qE '^[[:space:]]+apply_secret ' <<<"${release_secret_fn}" || fail "scripts/k8s-install.sh does not create robotelos-release-db with apply_secret"
for k in ${rv_keys}; do
  grep -qE -- "(^|[[:space:]])${k} \"" <<<"${release_secret_fn}" || fail "scripts/k8s-install.sh creates robotelos-release-db without the key ${k}"
done
grep -qE -- '--set releaseStore\.revoker=true' "${install_script}" || fail "scripts/k8s-install.sh does not turn releaseStore.revoker on"
pass "scripts/k8s-install.sh creates every key of robotelos-release-db the fleet agent reads with releaseStore.revoker, and turns it on"
# The fleet's credential intake (issue 181, step 1): off by default, and then nothing of it renders. On, a Deployment of the
# data plane image with the role intake, a ClusterIP Service, an Ingress with TLS on the one path, a login of its own made by
# the fleet agent's last init container, and network rules that admit the intake port from the ingress controller alone.
# Development only: the file key provider refuses any other ROBOTELOS_ENVIRONMENT, and so does the chart.
for rendered in "${d}" "${rs}" "${rv}" "${gw}"; do
  # helm names every template file in a "# Source:" comment, even one that renders nothing but its licence header.
  has "$(grep -v '^# Source: ' <<<"${rendered}")" '[Ii]ntake' && fail "without intake.enabled the data plane chart renders a part of the intake"
done
pass "without intake.enabled nothing of the intake is rendered"
intake_fleet=0b4f6a2e-1c3d-4e5f-8a9b-0c1d2e3f4a5b # a test placeholder, not a real fleet
in_args=("${rs_args[@]}" --set intake.enabled=true --set "intake.fleetID=${intake_fleet}")
in="$(helm template robotelos-data "${data}" "${in_args[@]}")"
indeploy="$(helm template robotelos-data "${data}" "${in_args[@]}" -s templates/intake.yaml)"
for want in '^kind: Deployment$' '^  name: robotelos-intake$' 'name: ROBOTELOS_DATAPLANE_ROLES, value: intake' \
  'name: ROBOTELOS_ENVIRONMENT, value: development' "name: ROBOTELOS_INTAKE_FLEET_ID, value: \"${intake_fleet}\"" \
  'name: ROBOTELOS_INTAKE_FLEET_CLASS, value: nonprod' \
  'name: ROBOTELOS_INTAKE_JWKS_URL, value: "http://robotelos-controlplane\.robotelos-control\.svc:8090/\.well-known/jwks\.json"' \
  'name: ROBOTELOS_INTAKE_ISSUER, value: "robotelos-control"' 'name: ROBOTELOS_INTAKE_ADDR, value: ":8789"' \
  'name: ROBOTELOS_INTAKE_KEY_FILE, value: /etc/robotelos/intake-key/master-key' \
  'valueFrom: \{secretKeyRef: \{name: robotelos-release-db, key: intake-url\}\}' \
  'secretName: robotelos-intake-key, items: \[\{key: master-key, path: master-key\}\], defaultMode: 0440\}$' \
  'tcpSocket: \{port: http\}' 'containerPort: 8789' 'automountServiceAccountToken: false' \
  '^kind: Service$' 'type: ClusterIP' '^kind: Ingress$' 'ingressClassName: traefik' 'path: /v1/intake' 'pathType: Exact' \
  'secretName: robotelos-intake-tls' 'hosts: \["intake\.robotelos\.localhost"\]' 'host: "intake\.robotelos\.localhost"'; do
  has "${indeploy}" "${want}" || fail "the intake is incomplete: no ${want}"
done
has "${indeploy}" '^  tls:$' || fail "the intake's Ingress has no tls"
# The defaults follow the run on kind with Traefik (issue 181): the Ingress binds Traefik's websecure entry point alone, with
# TLS, so Traefik's web entry point answers 404 for the intake (one run on kind, issue 181); a grant sent in plain HTTP has
# already travelled in clear. Nothing of the archived ingress-nginx is left.
for want in '^    traefik\.ingress\.kubernetes\.io/router\.entrypoints: websecure$' '^    traefik\.ingress\.kubernetes\.io/router\.tls: "true"$'; do
  has "${indeploy}" "${want}" || fail "the intake's Ingress lacks the annotation ${want}"
done
has "${in}" 'nginx' && fail "the intake still renders a part of ingress-nginx"
# Hardening, per place: the pod runs as non-root under the runtime's seccomp profile, and each of its containers has a
# read-only root file system, no privilege escalation and no capabilities.
podsec="$(awk '/^      securityContext:$/{f=1;next} f && /^      [^ ]/{f=0} f' <<<"${indeploy}")"
for want in '^        runAsNonRoot: true$' '^        runAsUser: 65532$' '^        fsGroup: 65532$' '^        seccompProfile: \{type: RuntimeDefault\}$'; do
  has "${podsec}" "${want}" || fail "the intake's pod security context lacks ${want}: '${podsec}'"
done
container_of() { # name, rendered -> the container's lines
  awk -v n="        - name: $1" '$0 == n {f=1; print; next} f && (/^        - name: / || /^      [^ ]/) {f=0} f' <<<"$2"
}
for c_name in wait-for-login intake; do
  csec="$(container_of "${c_name}" "${indeploy}" | awk '/^          securityContext:$/{f=1;next} f && /^          [^ ]/{f=0} f')"
  for want in '^            readOnlyRootFilesystem: true$' '^            allowPrivilegeEscalation: false$' '^            capabilities: \{drop: \[ALL\]\}$'; do
    has "${csec}" "${want}" || fail "the intake's container ${c_name} lacks ${want}"
  done
  has "${csec}" 'runAsUser: 0$|privileged: true|runAsNonRoot: false' && fail "the intake's container ${c_name} runs as root or privileged"
done
for not in owner-url owner-password writer-url revoker-url 'postgres://' httpGet; do
  has "${indeploy}" "${not}" && fail "the intake's pod gets ${not}: only intake-url and a tcpSocket probe belong there"
done
for want in 'robotelos_fleet_intake=robotelos_secret_intake' 'name: ROBOTELOS_ROLE_PASSWORD_ROBOTELOS_FLEET_INTAKE' 'key: intake-password'; do
  has "${in}" "${want}" || fail "with intake.enabled the fleet agent makes no intake login: no ${want}"
done
inagent="$(helm template robotelos-data "${data}" "${in_args[@]}" -s templates/fleet-agent.yaml)"
has "${in}" 'INTAKE_PASSWORD"|intake_password=' && fail "with intake.enabled the intake's password is a psql argument"
inits="$(awk '/^      initContainers:/{f=1;next} /^      containers:/{f=0} f && /^        - name: /{print $3}' <<<"${inagent}" | tr '\n' ' ')"
[ "${inits}" = "create-database migrate writer-login " ] || fail "with intake.enabled the fleet agent's init containers are '${inits}', not create-database, migrate, writer-login"
has "$(awk '/^        - name: agent$/{f=1} f' <<<"${inagent}")" 'intake' && fail "the fleet agent's own container gets a part of the intake"
inpol="$(helm template robotelos-data "${data}" "${in_args[@]}" -s templates/networkpolicy.yaml)"
for want in '^  name: robotelos-data-ingress$' 'matchExpressions: \[\{key: app, operator: NotIn, values: \[robotelos-intake\]\}\]' \
  '^  name: robotelos-intake-ingress$' 'podSelector: \{matchLabels: \{app: robotelos-intake\}\}' \
  '^        - namespaceSelector: \{matchLabels: \{kubernetes\.io/metadata\.name: traefik\}\}$' \
  '^          podSelector: \{matchLabels: \{"app\.kubernetes\.io/name":"traefik"\}\}$' \
  '\{port: 8789, protocol: TCP\}'; do
  has "${inpol}" "${want}" || fail "the intake's network rules are incomplete: no ${want}"
done
[ "$(grep -c '^kind: NetworkPolicy' <<<"${inpol}")" = 2 ] || fail "with intake.enabled the data chart does not render exactly two network policies"
has "${in}" '^kind: Secret' && fail "with intake.enabled the data plane chart renders a Secret"
has "${in}" '^kind: (ClusterRole|ClusterRoleBinding)$' && fail "with intake.enabled the data plane chart renders a cluster-wide role"
has "${in}" '(^|[^O])(SUPERUSER|BYPASSRLS)' && fail "with intake.enabled a login is a superuser or bypasses row level security"
kubeconform -strict -summary -ignore-missing-schemas - >/dev/null <<<"${in}" || fail "the intake does not render valid Kubernetes"
helm lint "${data}" "${in_args[@]}" >/dev/null || fail "robotelos-data does not lint with intake.enabled"
intake_refuses() { # message, helm template arguments...
  local want="$1" out; shift
  if out="$(helm template x "${data}" "$@" 2>&1)"; then fail "the intake renders although: ${want}"; fi
  has "${out}" "${want}" || fail "the intake is refused without the message '${want}': ${out}"
}
intake_refuses 'intake.enabled needs releaseStore.dev' "${data_args[@]}" --set intake.enabled=true --set "intake.fleetID=${intake_fleet}"
intake_refuses 'intake.fleetID is required' "${rs_args[@]}" --set intake.enabled=true
intake_refuses 'intake.fleetID must be' "${rs_args[@]}" --set intake.enabled=true --set intake.fleetID=nonprod
intake_refuses 'intake.environment must be development' "${in_args[@]}" --set intake.environment=production
intake_refuses 'intake.environment must be development' "${in_args[@]}" --set intake.environment=test
intake_refuses 'intake.fleetClass must be prod or nonprod' "${in_args[@]}" --set intake.fleetClass=dev
# An empty value fails the render, not the pod: an empty controller label map would admit every pod of the controller's
# namespace, and helm's required lets an empty map through.
# helm merges a user's {} into the defaults, so the map gets empty when each default key is set to null.
no_labels="${pkgdir}/no-labels.yaml"
printf '%s\n' 'intake: {ingress: {controller: {podLabels: {app.kubernetes.io/name: null}}}}' >"${no_labels}"
intake_refuses 'intake.ingress.controller.podLabels must name the ingress controller' "${in_args[@]}" -f "${no_labels}"
intake_refuses 'intake.ingress.controller.podLabels must name the ingress controller' "${in_args[@]}" --set intake.ingress.controller.podLabels=null
intake_refuses 'intake.ingress.controller.namespace is required' "${in_args[@]}" --set intake.ingress.controller.namespace=
intake_refuses 'intake.ingress.className is required' "${in_args[@]}" --set intake.ingress.className=
intake_refuses 'intake.ingress.host is required' "${in_args[@]}" --set intake.ingress.host=
intake_refuses 'intake.ingress.tlsSecret is required' "${in_args[@]}" --set intake.ingress.tlsSecret=
intake_refuses 'intake.masterKeySecret is required' "${in_args[@]}" --set intake.masterKeySecret=
intake_refuses 'intake.issuer is required' "${in_args[@]}" --set intake.issuer=
intake_refuses 'intake.port is required' "${in_args[@]}" --set intake.port=
intake_refuses 'intake.port is required' "${in_args[@]}" --set intake.port=0
intake_refuses 'intake.port is required' "${in_args[@]}" --set intake.port=-1
intake_refuses 'intake.port is required' "${in_args[@]}" --set intake.port=65536
intake_refuses 'intake.controlPlaneNamespace is required without intake.jwksURL' "${in_args[@]}" --set intake.controlPlaneNamespace=
# Another controller replaces the Traefik defaults: helm merges maps, so it sets each Traefik key to null, both annotations
# and the label, and names its own class, namespace and label. Then neither the intake's Ingress nor its network rule
# (comments aside) says traefik.
other_ctl="${pkgdir}/other-controller.yaml"
cat >"${other_ctl}" <<'YAML'
intake:
  ingress:
    className: other-class
    annotations:
      traefik.ingress.kubernetes.io/router.entrypoints: null
      traefik.ingress.kubernetes.io/router.tls: null
    controller:
      namespace: other-ingress
      podLabels:
        app.kubernetes.io/name: null
        example.test/controller: other
YAML
other_ing="$(helm template x "${data}" "${in_args[@]}" -f "${other_ctl}" -s templates/intake.yaml | awk '/^---/{f=0} /^kind: Ingress$/{f=1} f' | grep -v '^ *#')"
other_pol="$(helm template x "${data}" "${in_args[@]}" -f "${other_ctl}" -s templates/networkpolicy.yaml | awk '/^---/{f=0} /^  name: robotelos-intake-ingress$/{f=1} f' | grep -v '^ *#')"
has "${other_ing}" 'ingressClassName: other-class' || fail "another controller's class is not the intake's: '${other_ing}'"
has "${other_ing}" '^  annotations:' && fail "the Traefik annotations stay on the intake's Ingress after another controller nulls them: '${other_ing}'"
has "${other_pol}" '^        - namespaceSelector: \{matchLabels: \{kubernetes\.io/metadata\.name: other-ingress\}\}$' || fail "another controller's namespace is not admitted: '${other_pol}'"
has "${other_pol}" '^          podSelector: \{matchLabels: \{"example\.test/controller":"other"\}\}$' || fail "another controller's labels are not exactly its own: '${other_pol}'"
for part in "${other_ing}" "${other_pol}"; do
  grep -qi 'traefik' <<<"${part}" && fail "another controller's intake still says traefik: '${part}'"
done
# With its own JWKS URL the intake needs no control plane namespace.
jwks_own="$(helm template x "${data}" "${in_args[@]}" --set intake.controlPlaneNamespace= --set intake.jwksURL=https://cp.example.test/.well-known/jwks.json -s templates/intake.yaml)" \
  || fail "the intake with its own jwksURL is refused without a control plane namespace"
has "${jwks_own}" 'name: ROBOTELOS_INTAKE_JWKS_URL, value: "https://cp\.example\.test/\.well-known/jwks\.json"' || fail "the intake ignores intake.jwksURL"
pass "with intake.enabled the intake runs development-only with its own login, an Ingress with TLS and a port the ingress controller alone reaches"
# The control plane's web port for the intake's JWKS: only with intakeNamespace, and then for the intake's label alone.
has "${c}" 'robotelos-intake' && fail "without intakeNamespace the control plane chart admits the intake"
web8090() { awk 'function flush() { if (r ~ /port: 8090/) printf "%s", r; r="" } /^ *#/ { next } /^    - (from|ports):/ { flush(); next } { r = r $0 "\n" } END { flush() }' <<<"$1"; }
cpol="$(helm template robotelos-control "${control}" "${control_args[@]}" --set webAPI.nodePortEnabled=false --set intakeNamespace=robotelos-data \
  --set ui.enabled=true --set ui.gatewayURL=http://robotelos-gateway.robotelos-data.svc:8787 --set ui.gatewayEnvironment=dev --set ui.gatewayFleetID=6f1c2b9e-3a1d-4c55-9d0e-1a2b3c4d5e6f -s templates/networkpolicy.yaml)"
want_8090='        - namespaceSelector: {matchLabels: {kubernetes.io/metadata.name: robotelos-data}}
          podSelector: {matchLabels: {app: robotelos-gateway}}
      ports:
        - {port: 8090, protocol: TCP}
        - namespaceSelector: {matchLabels: {kubernetes.io/metadata.name: robotelos-data}}
          podSelector: {matchLabels: {app: robotelos-intake}}
      ports:
        - {port: 8090, protocol: TCP}'
[ "$(web8090 "${cpol}")" = "${want_8090}" ] || fail "port 8090 is not admitted from the gateway and the intake alone: '$(web8090 "${cpol}")'"
helm lint "${control}" "${control_args[@]}" --set webAPI.nodePortEnabled=false --set intakeNamespace=robotelos-data >/dev/null || fail "robotelos-control does not lint with intakeNamespace"
pass "with intakeNamespace the control plane admits port 8090 from the intake's label, and without the NodePort from it and the gateway alone"
both="$(helm template robotelos-data "${data}" "${gw_args[@]}" --set releaseStore.dev=true)"
[ "$(grep -cE '^kind: StatefulSet' <<<"${both}")" = 1 ] || fail "gateway and release store do not share one development PostgreSQL"
for want in 'name: robotelos-gateway' 'secretKeyRef: \{name: robotelos-conversation-db, key: owner-password\}' \
  'name: ROBOTELOS_MIGRATIONS_DIR, value: "/migrations/app:/migrations/data"' 'name: ROBOTELOS_FLEET_DATA_DATABASE_URL_FILE'; do
  has "${both}" "${want}" || fail "gateway and release store together: no ${want}"
done
has "${both}" "/migrations/control" && fail "the data plane chart migrates the control chain: it shares versions with the data chain"
has "${both}" "name: POSTGRES_DB, value: robotelos_data" || fail "the development PostgreSQL does not create robotelos_data, the one data database"
has "${both}" "psql -X -v ON_ERROR_STOP=1 -h robotelos-conversation-db -U robotelos -d postgres -f /sql/database.sql" || fail "the fleet agent bootstraps the data database through another database than postgres"
pass "the gateway and the release store share robotelos_data, with the engine chain and the data chain and no control chain"
off="$(helm template robotelos-data "${data}" "${data_args[@]}" -s templates/fleet-agent.yaml)"
has "${off}" 'name: ROBOTELOS_FLEET_RELEASE_DIR, value: /var/lib/robotelos/releases' || fail "without releaseStore.dev the fleet agent has no release directory"
for not in ROBOTELOS_FLEET_DATA_DATABASE_URL_FILE initContainers release-db; do
  has "${off}" "${not}" && fail "releaseStore.dev=false still renders ${not}"
done
pass "without releaseStore.dev the fleet agent activates releases in a directory"
for m in app control data; do
  grep -qE "^COPY db/(control/|data/)?migrations/ /migrations/${m}/\$" "${root}/deploy/release/Dockerfile.migrate" || fail "the migrate image does not hold the ${m} migrations"
done
pass "the migrate image holds the app, control and data migrations the charts name"

# Grafana for the kind installation: a development chart of its own, and optional chart values that make the control
# plane and the gateway export to it.
obs="${root}/deploy/helm/robotelos-observability-dev"
obs_args=(--namespace robotelos-observability --set podCIDR=10.244.0.0/16)
o="$(helm template robotelos-observability "${obs}" "${obs_args[@]}")"
helm lint "${obs}" "${obs_args[@]}" >/dev/null && pass "robotelos-observability-dev lints"
kubeconform -strict -summary - >/dev/null <<<"${o}" || fail "the observability chart does not render valid Kubernetes"
has "${o}" '^kind: Secret' && fail "the observability chart renders a Secret"
for want in 'name: GF_AUTH_ANONYMOUS_ENABLED, value: "false"' 'name: GF_SECURITY_ADMIN_PASSWORD' \
  'secretKeyRef: \{name: robotelos-grafana-admin, key: admin-password\}' 'nodePort: 30330' 'externalTrafficPolicy: Local' \
  'policyTypes: \[Ingress, Egress\]' 'egress: \[\]' 'except: \["10.244.0.0/16"\]' 'app: robotelos-controlplane' 'app: robotelos-gateway'; do
  has "${o}" "${want}" || fail "the observability chart is incomplete: no ${want}"
done
[ "$(grep -c '^kind: Deployment' <<<"${o}")" = 1 ] || fail "the observability chart does not render exactly one deployment"
pass "the observability chart renders Grafana with a password, no anonymous access, no egress and no Secret"
# Sign in with Keycloak: off by default, and then nothing of it is rendered and Grafana's pod has no egress (the one
# policy of the namespace has an empty egress list). With sso.enabled the browser and the pod use the realm's issuer
# name; the pod maps it to Keycloak's ClusterIP, and a policy of its own admits Keycloak's pod port and nothing else.
for not in GF_AUTH_GENERIC_OAUTH GF_SERVER_ROOT_URL hostAliases keycloak robotelos-grafana-sso; do
  has "${o}" "${not}" && fail "without sso.enabled the observability chart renders ${not}"
done
[ "$(grep -c '^kind: NetworkPolicy' <<<"${o}")" = 1 ] || fail "without sso.enabled the observability chart renders more than one network policy"
[ "$(grep -cE '^ +egress:' <<<"${o}")" = 1 ] && has "${o}" 'egress: \[\]' || fail "without sso.enabled Grafana's pod has egress"
sso_args=("${obs_args[@]}" --set sso.enabled=true)
sso="$(helm template robotelos-observability "${obs}" "${sso_args[@]}")"
ssodeploy="$(helm template robotelos-observability "${obs}" "${sso_args[@]}" -s templates/grafana.yaml)"
ssopolicy="$(helm template robotelos-observability "${obs}" "${sso_args[@]}" -s templates/networkpolicy.yaml)"
oidc='http://keycloak.robotelos.localhost:8081/realms/robotelos/protocol/openid-connect'
for want in 'name: GF_SERVER_ROOT_URL, value: "http://127\.0\.0\.1:3330/"' 'name: GF_AUTH_GENERIC_OAUTH_ENABLED, value: "true"' \
  'name: GF_AUTH_GENERIC_OAUTH_NAME, value: "Keycloak"' 'name: GF_AUTH_GENERIC_OAUTH_CLIENT_ID, value: "robotelos-grafana"' \
  'name: GF_AUTH_GENERIC_OAUTH_CLIENT_SECRET' 'secretKeyRef: \{name: robotelos-grafana-sso, key: client-secret\}' \
  'name: GF_AUTH_GENERIC_OAUTH_SCOPES, value: "openid profile email"' \
  "name: GF_AUTH_GENERIC_OAUTH_AUTH_URL, value: \"${oidc}/auth\"" \
  "name: GF_AUTH_GENERIC_OAUTH_TOKEN_URL, value: \"${oidc}/token\"" \
  "name: GF_AUTH_GENERIC_OAUTH_API_URL, value: \"${oidc}/userinfo\"" \
  "name: GF_AUTH_GENERIC_OAUTH_ROLE_ATTRIBUTE_PATH, value: \"email == 'admin@robotelos\.ai' && 'GrafanaAdmin' \|\| 'Viewer'\"" \
  'name: GF_AUTH_GENERIC_OAUTH_ALLOW_ASSIGN_GRAFANA_ADMIN, value: "true"' \
  'name: GF_AUTH_GENERIC_OAUTH_ROLE_ATTRIBUTE_STRICT, value: "false"' \
  'name: GF_AUTH_ANONYMOUS_ENABLED, value: "false"' 'name: GF_SECURITY_ADMIN_PASSWORD' \
  'hostAliases:' 'ip: "10\.96\.100\.81"' 'hostnames: \["keycloak\.robotelos\.localhost"\]'; do
  has "${ssodeploy}" "${want}" || fail "sign in with Keycloak is incomplete: no ${want}"
done
has "${ssodeploy}" 'GF_AUTH_BASIC_ENABLED|GF_AUTH_DISABLE_LOGIN_FORM' && fail "sign in with Keycloak changes password login"
has "${sso}" '^kind: Secret' && fail "the observability chart renders a Secret with sso.enabled"
# The issuer's host, port and address are the control plane chart's: the pod and the browser must see one issuer.
cval() { awk '/^keycloak:/{f=1;next} /^[^ #]/{f=0} f && $1 == "'"$1"':" {print $2}' "${control}/values.yaml"; }
sval() { awk '/^sso:/{f=1;next} /^[^ #]/{f=0} f' "${obs}/values.yaml" | awk '/^  keycloak:/{g=1;next} /^  [^ ]/{g=0} g && $1 == "'"$1"':" {print $2}'; }
for k in host port clusterIP; do
  [ -n "$(cval "${k}")" ] && [ "$(sval "${k}")" = "$(cval "${k}")" ] || fail "sso.keycloak.${k} '$(sval "${k}")' is not keycloak.${k} '$(cval "${k}")' of robotelos-control"
done
[ "$(grep -c '^kind: NetworkPolicy' <<<"${ssopolicy}")" = 2 ] || fail "with sso.enabled the observability chart does not render exactly two network policies"
egress_policy="$(awk 'BEGIN{RS="---\n"} /name: robotelos-grafana-sso-egress/' <<<"${ssopolicy}")"
want_egress='spec:
  podSelector: {matchLabels: {app: robotelos-grafana}}
  policyTypes: [Egress]
  egress:
    - to:
        - namespaceSelector: {matchLabels: {kubernetes.io/metadata.name: robotelos-control}}
          podSelector: {matchLabels: {app: robotelos-keycloak}}
      ports:
        - {port: 8080, protocol: TCP}'
[ "$(sed -n '/^spec:/,$p' <<<"${egress_policy}")" = "${want_egress}" ] || fail "Grafana's egress is not Keycloak's pod port alone: '${egress_policy}'"
has "${egress_policy}" 'port: (53|8081)' && fail "Grafana's egress has DNS or the Service port, which Keycloak's pod does not serve"
kubeconform -strict -summary - >/dev/null <<<"${sso}" || fail "sign in with Keycloak does not render valid Kubernetes"
helm lint "${obs}" "${sso_args[@]}" >/dev/null || fail "robotelos-observability-dev does not lint with sso.enabled"
pass "with sso.enabled Grafana signs in with Keycloak, maps its admin, and reaches Keycloak's pod port and nothing else"
for realm in "${root}/deploy/dev/keycloak/robotelos-realm.json" "${control}/files/robotelos-realm.json"; do
  client="$(awk '/"clientId": "robotelos-grafana"/{f=1} f&&/"clientId": "robotelos-cli"/{exit} f' "${realm}")"
  for want in '"publicClient": false' '"standardFlowEnabled": true' '"directAccessGrantsEnabled": false' \
    '"implicitFlowEnabled": false' '"serviceAccountsEnabled": false' '"http://127\.0\.0\.1:3330/login/generic_oauth"' \
    '"http://127\.0\.0\.1:3330"' '"basic",' '"profile",' \
    '^ +"email"$'; do
    has "${client}" "${want}" || fail "the realm's robotelos-grafana client has no ${want} (${realm})"
  done
  has "${client}" '"secret"' && fail "the realm holds a secret for robotelos-grafana"
  grep -B1 '"clientId": "robotelos-grafana"' "${realm}" | grep -q '"id": "5a0e6c1b-0c2d-4f0a-9d11-0000000000b1",' || fail "the realm's robotelos-grafana client has no pinned id (${realm})"
done
pass "the development realm has the robotelos-grafana client: confidential, standard flow only, the email scope, a pinned id (the install script sets the secret by it), no secret"
for rendered in "${c}" "${gw}"; do
  has "${rendered}" 'OTEL_' && fail "a chart exports telemetry without being asked to"
done
tel=(--set telemetry.endpoint=http://collector:4318 --set-string telemetry.metricExportInterval=5000)
for rendered in "$(helm template robotelos-control "${control}" "${control_args[@]}" "${tel[@]}")" "$(helm template robotelos-data "${data}" "${gw_args[@]}" "${tel[@]}")"; do
  has "${rendered}" 'name: OTEL_EXPORTER_OTLP_ENDPOINT, value: "http://collector:4318"' || fail "telemetry.endpoint is ignored"
  has "${rendered}" 'name: OTEL_METRIC_EXPORT_INTERVAL, value: "5000"' || fail "telemetry.metricExportInterval is ignored"
  [ "$(grep -c 'name: OTEL_EXPORTER_OTLP_ENDPOINT' <<<"${rendered}")" = 1 ] || fail "more than one workload of a chart exports telemetry"
done
has "$(helm template robotelos-data "${data}" "${data_args[@]}" "${tel[@]}")" 'OTEL_' && fail "a data plane without a gateway exports telemetry"
pass "only the control plane and the gateway export telemetry, and only with telemetry.endpoint"

if has "${d}" '^  name: robotelos-engine$'; then
  fail "the optional engine renders by default"
fi
external="$(helm template robotelos-data "${data}" "${data_args[@]}" --set gateway.enabled=true,gateway.externalConfig=true,engine.enabled=true \
  --set image.dataPlane.tag=test --set 'gateway.envFrom[0].configMapRef.name=gateway-settings,engine.envFrom[0].secretRef.name=engine-settings')"
for want in '^  name: robotelos-gateway$' '^  name: robotelos-engine$' 'value: gateway' 'value: "engine"' \
  'image: "?ghcr.io/robotelos/robotelos-data-plane:test"?' 'name: gateway-settings' 'name: engine-settings' 'name: ROBOTELOS_GATEWAY_GRPC_ADDR, value: "off"'; do
  has "${external}" "${want}" || fail "the standalone gateway and engine lack ${want}"
done
has "${external}" 'name: robotelos-conversation-db|targetPort: grpc|name: robotelos-gateway-logins' && fail "the external gateway still includes development configuration"
helm template robotelos-data "${data}" "${data_args[@]}" --set engine.enabled=true >/dev/null 2>&1 && fail "the engine renders without settings"
helm template robotelos-data "${data}" "${data_args[@]}" --set gateway.enabled=true,gateway.externalConfig=true >/dev/null 2>&1 && fail "the external gateway renders without settings"
printf '%s\n' "${external}" | kubeconform -strict -summary -ignore-missing-schemas - >/dev/null
release_external="$(helm template robotelos-data "${data}" "${data_args[@]}" \
  --set gateway.enabled=true,gateway.externalConfig=true,releaseStore.dev=true \
  --set 'gateway.envFrom[0].configMapRef.name=gateway-settings' -s templates/conversation-db.yaml)"
has "${release_external}" 'secretKeyRef: \{name: robotelos-release-db, key: owner-password\}' || fail "the external gateway leaves the development release database without its owner secret"
gateway_grpc="$(helm template robotelos-data "${data}" "${gw_args[@]}" --set gateway.grpcEnabled=true)"
for want in 'name: ROBOTELOS_GATEWAY_GRPC_ADDR, value: ":8788"' 'containerPort: 8788' 'targetPort: grpc'; do
  has "${gateway_grpc}" "${want}" || fail "the gRPC gateway lacks ${want}"
done
pass "the gateway and engine render as independent workloads with configurable images and listeners"
mcp="$(helm template robotelos-control "${control}" "${control_args[@]}" --set image.mcpServer.tag=test)"
has "${mcp}" 'image: "?ghcr.io/robotelos/robotelos-mcp-server:test"?' || fail "the MCP image tag is not selected"
check_images "mcp tag" "${mcp}" ghcr.io/robotelos ""
pass "the MCP Deployment takes its own image tag"
api="$(helm template robotelos-control "${control}" "${control_args[@]}" --set image.controlPlane.tag=test)"
has "${api}" 'image: "?ghcr.io/robotelos/robotelos-control-plane:test"?' || fail "the Control Plane image tag is not selected"
has "${api}" 'image: "?ghcr.io/robotelos/robotelos-migrate:0.0.0-dev"?' || fail "the Control Plane lost its migration init container, or the migrate image follows the Control Plane's tag"
has "${api}" 'name: ROBOTELOS_MIGRATIONS_DIR, value: "/migrations/app:/migrations/control"' || fail "the control plane's migrate container does not name its migrations"
pass "the Control Plane takes its own image tag while keeping migrations"
# Profiling goes with externally provisioned gateway settings and operator volumes, next to the engine workload.
profiled_external="$(helm template robotelos-data "${data}" "${data_args[@]}" \
  --set gateway.enabled=true,gateway.externalConfig=true,engine.enabled=true,profiling.enabled=true,profiling.pyroscopeURL=http://p:4040 \
  --set 'gateway.envFrom[0].configMapRef.name=gateway-settings,engine.envFrom[0].secretRef.name=engine-settings' \
  --set 'gateway.volumes[0].name=settings,gateway.volumes[0].emptyDir.medium=Memory,gateway.volumeMounts[0].name=settings,gateway.volumeMounts[0].mountPath=/etc/robotelos')"
for want in '^  name: robotelos-engine$' '^        - name: alloy$' 'checksum/alloy: [0-9a-f]{64}' 'name: ROBOTELOS_GATEWAY_DIAG_ADDR, value: "127\.0\.0\.1:6060"' \
  '^  name: robotelos-gateway-alloy$' 'name: alloy-config, configMap: ' 'name: alloy-data, emptyDir: ' 'name: gateway-settings' 'mountPath: /etc/robotelos' 'medium: Memory'; do
  has "${profiled_external}" "${want}" || fail "the profiled external gateway lacks ${want}"
done
has "${profiled_external}" 'checksum/logins|name: robotelos-gateway-logins' && fail "the profiled external gateway includes development configuration"
printf '%s\n' "${profiled_external}" | kubeconform -strict -summary -ignore-missing-schemas - >/dev/null || fail "profiling with external settings does not render valid Kubernetes"
pass "the gateway's profiler goes with external settings, its own volumes and the engine workload"
# Continuous profiling of the gateway, for development: off by default, and then nothing of it is rendered.
for not in alloy ROBOTELOS_GATEWAY_DIAG pyroscope profiling 6060 12345; do
  has "${gw}" "${not}" && fail "without profiling.enabled the data plane renders ${not}"
done
has "$(helm template robotelos-data "${data}" "${gw_args[@]}" -s templates/gateway.yaml)" 'emptyDir' && fail "without profiling.enabled the gateway has a scratch volume"
pass "without profiling.enabled the gateway has no profiler, sidecar or volume of it"
prof_args=("${gw_args[@]}" --set profiling.enabled=true --set profiling.pyroscopeURL=http://robotelos-pyroscope.robotelos-observability.svc:4040)
prof="$(helm template robotelos-data "${data}" "${prof_args[@]}")"
for want in 'name: ROBOTELOS_GATEWAY_DIAG_ADDR, value: "127\.0\.0\.1:6060"' '^        - name: alloy$' \
  'image: grafana/alloy:v[0-9]+\.[0-9]+\.[0-9]+@sha256:[0-9a-f]{64}$' 'storage\.path=/var/lib/alloy/data' \
  'server\.http\.listen-addr=127\.0\.0\.1:12345' 'disable-reporting' '"__address__" = "127\.0\.0\.1:6060"' \
  '"service_name" = "robotelos-gateway"' 'url = "http://robotelos-pyroscope\.robotelos-observability\.svc:4040"' \
  'automountServiceAccountToken: false'; do
  has "${prof}" "${want}" || fail "the gateway's profiling is incomplete: no ${want}"
done
has "${prof}" 'ROBOTELOS_GATEWAY_DIAG_ALLOW_REMOTE' && fail "profiling opens the gateway's diagnostics beyond loopback"
gwdeploy="$(helm template robotelos-data "${data}" "${prof_args[@]}" -s templates/gateway.yaml)"
has "$(awk '/^        - name: alloy$/{f=1;print;next} f && /^(      [a-zA-Z]|        - name:|---)/{f=0} f' <<<"${gwdeploy}")" 'readOnlyRootFilesystem: true' || fail "the alloy sidecar's file system is not read-only"
has "$(awk '/^        - name: alloy$/{f=1;print;next} f && /^(      [a-zA-Z]|        - name:|---)/{f=0} f' <<<"${gwdeploy}")" 'allowPrivilegeEscalation: false' || fail "the alloy sidecar may escalate privileges"
has "${gwdeploy}" 'name: alloy-data, emptyDir: ' || fail "the alloy sidecar has no emptyDir for its storage"
kubeconform -strict -summary -ignore-missing-schemas - >/dev/null <<<"${prof}" || fail "profiling does not render valid Kubernetes"
helm lint "${data}" "${prof_args[@]}" >/dev/null || fail "robotelos-data does not lint with profiling"
helm template x "${data}" "${gw_args[@]}" --set profiling.enabled=true >/dev/null 2>&1 && fail "profiling renders without an address of Pyroscope"
has "$(helm template robotelos-data "${data}" "${data_args[@]}" --set profiling.enabled=true --set profiling.pyroscopeURL=http://p:4040)" 'robotelos-gateway-alloy|ROBOTELOS_GATEWAY_DIAG' && fail "a data plane without a gateway renders the gateway's profiler"
pass "with profiling.enabled the gateway serves pprof on loopback only, and a pinned, hardened sidecar sends it to Pyroscope"
# The control plane and the fleet agent, the same way.
for rendered in "${c}" "${d}"; do
  has "${rendered}" 'name: alloy|DIAG_ADDR|pyroscope|127\.0\.0\.1:(6060|12345)' && fail "without profiling.enabled the control plane or the fleet agent renders a profiler"
done
pass "without profiling.enabled the control plane and the fleet agent have no profiler or sidecar"
purl=(--set profiling.enabled=true --set profiling.pyroscopeURL=http://robotelos-pyroscope.robotelos-observability.svc:4040)
profiled() { # service, variable, chart, template, helm template arguments...
  local service="$1" var="$2" chart="$3" template="$4" all deploy sidecar want
  shift 4
  all="$(helm template x "${chart}" "$@" "${purl[@]}")"
  deploy="$(helm template x "${chart}" "$@" "${purl[@]}" -s "templates/${template}")"
  for want in "name: ${var}, value: \"127\.0\.0\.1:6060\"" '^        - name: alloy$' \
    'image: grafana/alloy:v[0-9]+\.[0-9]+\.[0-9]+@sha256:[0-9a-f]{64}$' 'storage\.path=/var/lib/alloy/data' \
    'server\.http\.listen-addr=127\.0\.0\.1:12345' 'disable-reporting' 'automountServiceAccountToken: false' \
    'name: alloy-data, emptyDir: ' 'checksum/alloy: [0-9a-f]{64}'; do
    has "${deploy}" "${want}" || fail "the profiling of ${service} is incomplete: no ${want}"
  done
  for want in '"__address__" = "127\.0\.0\.1:6060"' "\"service_name\" = \"${service}\"" 'scrape_interval = "15s"' \
    'url = "http://robotelos-pyroscope\.robotelos-observability\.svc:4040"'; do
    has "${all}" "${want}" || fail "the alloy configuration of ${service} is incomplete: no ${want}"
  done
  sidecar="$(awk '/^        - name: alloy$/{f=1;print;next} f && /^(      [a-zA-Z]|        - name:|---)/{f=0} f' <<<"${deploy}")"
  has "${sidecar}" 'readOnlyRootFilesystem: true' || fail "${service}: the alloy sidecar's file system is not read-only"
  has "${sidecar}" 'allowPrivilegeEscalation: false' || fail "${service}: the alloy sidecar may escalate privileges"
  has "${sidecar}" 'serviceaccount|credential|token' && fail "${service}: the alloy sidecar mounts a token or a credential"
  has "${all}" 'DIAG_ALLOW_REMOTE' && fail "${service}: profiling opens diagnostics beyond loopback"
  kubeconform -strict -summary -ignore-missing-schemas - >/dev/null <<<"${all}" || fail "${service}: profiling does not render valid Kubernetes"
  helm lint "${chart}" "$@" "${purl[@]}" >/dev/null || fail "${service}: the chart does not lint with profiling"
  helm template x "${chart}" "$@" --set profiling.enabled=true >/dev/null 2>&1 && fail "${service}: profiling renders without an address of Pyroscope"
  return 0
}
profiled robotelos-controlplane ROBOTELOS_CONTROLPLANE_DIAG_ADDR "${control}" controlplane.yaml "${control_args[@]}"
profiled robotelos-fleet-agent ROBOTELOS_FLEET_DIAG_ADDR "${data}" fleet-agent.yaml "${data_args[@]}"
# The agent keeps its service account token, which the sidecar must not get.
has "$(helm template x "${data}" "${data_args[@]}" "${purl[@]}" -s templates/fleet-agent.yaml)" 'mountPath: /var/run/secrets/kubernetes\.io/serviceaccount' || fail "the profiled fleet agent has no service account token"
digests="$(cat "${control}/values.yaml" "${data}/values.yaml" | grep -E '^  image: grafana/alloy:[^@]+@sha256:[0-9a-f]{64}' || true)"
[ "$(wc -l <<<"${digests}")" -eq 2 ] && [ "$(sort -u <<<"${digests}" | wc -l)" -eq 1 ] || fail "the two charts do not pin the same alloy image: ${digests}"
pass "with profiling.enabled the control plane and the fleet agent serve pprof on loopback only, to the same pinned, hardened sidecar"
# Pyroscope has no authentication: it is reachable inside the cluster only, and by the profiled pods only.
services="$(awk 'function flush() { if (d ~ /\nkind: Service\n/ && d ~ /port: 4040/) print (d ~ /type: NodePort/ ? "NodePort" : "ClusterIP"); d="" }
  /^---/ { flush(); next } { d = d "\n" $0 } END { flush() }' <<<"${o}")"
[ "${services}" = ClusterIP ] || fail "port 4040 is not on exactly one ClusterIP service: '${services}'"
rule="$(helm template robotelos-observability "${obs}" "${obs_args[@]}" -s templates/networkpolicy.yaml \
  | awk 'function flush() { if (r ~ /port: 4040/) printf "%s", r; r="" } /^    - from:/ { flush(); next } { r = r $0 "\n" } END { flush() }')"
want_rule='        - namespaceSelector: {matchLabels: {kubernetes.io/metadata.name: robotelos-data}}
          podSelector: {matchLabels: {app: robotelos-gateway}}
        - namespaceSelector: {matchLabels: {kubernetes.io/metadata.name: robotelos-control}}
          podSelector: {matchLabels: {app: robotelos-controlplane}}
        - namespaceSelector: {matchLabels: {kubernetes.io/metadata.name: robotelos-data}}
          podSelector: {matchLabels: {app: robotelos-fleet-agent}}
        - namespaceSelector: {matchLabels: {kubernetes.io/metadata.name: robotelos-data}}
          podSelector: {matchLabels: {app: robotelos-engine}}
      ports:
        - {port: 4040, protocol: TCP}'
[ "${rule}" = "${want_rule}" ] || fail "port 4040 is not admitted from the four profiled pods alone: '${rule}'"
pass "Pyroscope is on a ClusterIP service only, admitted from the four profiled pods alone"

# The engine, which makes the gateway serve the goal agent. Off by default: then nothing of it is rendered and the
# gateway keeps the mock agent.
for rendered in "${gw}" "${prof}"; do
  has "${rendered}" 'robotelos-engine|ROBOTELOS_ENGINE|ROBOTELOS_MODELS|svc_engine_role|engine-url|engine-password|ENGINE_' && fail "without engine.enabled the data plane renders a part of the engine"
  has "${rendered}" 'name: ROBOTELOS_GATEWAY_AGENT, value: "mock"' || fail "without engine.enabled the gateway does not serve the mock agent"
done
pass "without engine.enabled nothing of the engine is rendered and the gateway serves the mock agent"
eng_args=("${gw_args[@]}" --set engine.enabled=true --set engine.models.ollamaURL=http://ollama.example:11434)
eng="$(helm template robotelos-data "${data}" "${eng_args[@]}")"
engdeploy="$(helm template robotelos-data "${data}" "${eng_args[@]}" -s templates/engine.yaml)"
for want in 'name: robotelos-engine' 'name: ROBOTELOS_DATAPLANE_ROLES, value: engine' \
  'name: ROBOTELOS_ENGINE_HTTP_ADDR, value: ":8790"' 'key: engine-url' 'key: app-url' \
  'name: ROBOTELOS_MODELS_NARRATOR, value: "qwen3:8b"' 'name: ROBOTELOS_MODELS_PLANNER, value: "qwen3:8b"' \
  'name: ROBOTELOS_MODELS_OLLAMA_URL, value: "http://ollama\.example:11434"' 'name: wait-for-login' \
  'automountServiceAccountToken: false' 'readOnlyRootFilesystem: true' 'allowPrivilegeEscalation: false'; do
  has "${engdeploy}" "${want}" || fail "the engine is incomplete: no ${want}"
done
for probe in startupProbe:healthz livenessProbe:healthz readinessProbe:readyz; do
  grep -A1 -E "^ +${probe%%:*}:" <<<"${engdeploy}" | grep -q "httpGet: {path: /${probe##*:}, port: http}" || fail "the engine has no ${probe%%:*} on /${probe##*:}"
done
has "${engdeploy}" 'containerPort: 8790' || fail "the engine's probes have no port"
has "${engdeploy}" '^  strategy: \{type: Recreate\}' || fail "the engine is not replaced by Recreate: a rollout would run two engines at once"
has "${engdeploy}" 'DIAG_ADDR|name: alloy' && fail "without profiling.enabled the engine renders a profiler"
for want in 'svc_engine_role=robotelos_engine' 'name: ROBOTELOS_ROLE_PASSWORD_SVC_ENGINE_ROLE' \
  'key: engine-password' 'name: ROBOTELOS_GATEWAY_AGENT, value: "goal"' \
  'name: ROBOTELOS_MODELS_INTERPRETER, value: "qwen3:8b"'; do
  has "${eng}" "${want}" || fail "the installation with the engine is incomplete: no ${want}"
done
has "${eng}" 'value: "mock"' && fail "with the engine the gateway still serves the mock agent"
has "${eng}" '(^|[^O])(SUPERUSER|BYPASSRLS)' && fail "the engine's login is a superuser or bypasses row level security"
has "${eng}" '^kind: Secret' && fail "the data plane chart renders a Secret"
[ "$(grep -E 'checksum/logins' <<<"${eng}")" != "$(grep -E 'checksum/logins' <<<"${gw}")" ] || fail "the checksum of the logins does not follow engine.enabled"
kubeconform -strict -summary -ignore-missing-schemas - >/dev/null <<<"${eng}" || fail "the engine does not render valid Kubernetes"
helm lint "${data}" "${eng_args[@]}" >/dev/null || fail "robotelos-data does not lint with the engine"
helm template x "${data}" "${data_args[@]}" --set engine.enabled=true --set engine.models.ollamaURL=http://o:1 >/dev/null 2>&1 && fail "the engine renders without the gateway"
helm template x "${data}" "${gw_args[@]}" --set engine.enabled=true >/dev/null 2>&1 && fail "the engine renders without the address of its model server"
pass "with engine.enabled the engine runs with its own login, probes and models, and the gateway serves the goal agent"
has "${engdeploy}" 'ROBOTELOS_ENGINE_PASS_LIMIT' && fail "without engine.passLimit the chart sets a pass limit instead of leaving the binary's default"
limited="$(helm template robotelos-data "${data}" "${eng_args[@]}" --set engine.passLimit=45m -s templates/engine.yaml)"
has "${limited}" 'name: ROBOTELOS_ENGINE_PASS_LIMIT, value: "45m"' || fail "engine.passLimit is ignored"
pass "engine.passLimit reaches the engine, and only when it is set"
has "${engdeploy}" 'ROBOTELOS_ENGINE_WORKERS' && fail "without engine.workers the chart sets a number of workers instead of leaving the binary's default"
crowded="$(helm template robotelos-data "${data}" "${eng_args[@]}" --set engine.workers=3 -s templates/engine.yaml)"
has "${crowded}" 'name: ROBOTELOS_ENGINE_WORKERS, value: "3"' || fail "engine.workers is ignored"
pass "engine.workers reaches the engine, and only when it is set"
has "${eng}" 'ROBOTELOS_MODELS_NUM_CTX' && fail "without engine.models.numCtx the chart sets a context window instead of leaving the binary's default"
windowed="$(helm template robotelos-data "${data}" "${eng_args[@]}" --set engine.models.numCtx=32768)"
[ "$(grep -c 'name: ROBOTELOS_MODELS_NUM_CTX, value: "32768"' <<<"${windowed}")" = 2 ] || fail "engine.models.numCtx does not reach both the gateway and the engine"
pass "engine.models.numCtx reaches the gateway and the engine, and only when it is set"
profiled robotelos-engine ROBOTELOS_ENGINE_DIAG_ADDR "${data}" engine.yaml "${eng_args[@]}"
pass "with profiling.enabled the engine serves pprof on loopback only, to the same hardened sidecar"

# The engine's MCP calls (robotelos/robotelos#470), for development only: off by default, and then nothing of them is
# rendered. Switched on, the operator lists the targets and the egress of the database, the model server and the MCP
# servers; the chart restricts the engine's egress to those rules and DNS, and refuses a rule that would open everything.
for rendered in "${d}" "${gw}" "${eng}" "${prof}"; do
  has "${rendered}" 'ROBOTELOS_ENGINE_MCP_|ROBOTELOS_ENGINE_ENVIRONMENT|robotelos-engine-egress|policyTypes: \[Egress\]' && fail "without engine.mcp.enabled the data plane renders a part of the MCP egress"
done
mcp_args=("${eng_args[@]}" --set engine.mcp.enabled=true --set 'engine.mcp.targets={https://mcp.example.com,http://mcp.internal:8080}'
  --set engine.mcp.allowHTTP=true --set 'engine.mcp.allowRanges={10.20.0.0/16}'
  --set-json 'engine.mcp.networkPolicy.databaseEgress=[{"to":[{"podSelector":{"matchLabels":{"app":"robotelos-conversation-db"}}}],"ports":[{"port":5432,"protocol":"TCP"}]}]'
  --set-json 'engine.mcp.networkPolicy.modelEgress=[{"to":[{"ipBlock":{"cidr":"10.30.0.0/16"}}],"ports":[{"port":11434,"protocol":"TCP"}]}]'
  --set-json 'engine.mcp.networkPolicy.serverEgress=[{"to":[{"namespaceSelector":{"matchLabels":{"kubernetes.io/metadata.name":"mcp"}}}],"ports":[{"port":"https","protocol":"TCP"}]}]')
mcp="$(helm template robotelos-data "${data}" "${mcp_args[@]}")"
mcp_eng="$(helm template robotelos-data "${data}" "${mcp_args[@]}" -s templates/engine.yaml)"
for want in 'name: ROBOTELOS_ENGINE_MCP_TARGETS, value: "https://mcp\.example\.com,http://mcp\.internal:8080"' \
  'name: ROBOTELOS_ENGINE_MCP_EGRESS_ALLOW, value: "10\.20\.0\.0/16"' 'name: ROBOTELOS_ENGINE_MCP_EGRESS_ALLOW_HTTP, value: "true"' \
  'name: ROBOTELOS_ENGINE_ENVIRONMENT, value: "dev"'; do
  has "${mcp_eng}" "${want}" || fail "with engine.mcp.enabled the engine lacks ${want}"
done
policy="$(awk 'BEGIN{RS="---"} /\n  name: robotelos-engine-egress\n/' <<<"${mcp}")"
[ -n "${policy}" ] || fail "with engine.mcp.enabled there is no NetworkPolicy robotelos-engine-egress"
for want in '^kind: NetworkPolicy$' '^  podSelector: \{matchLabels: \{app: robotelos-engine\}\}$' '^  policyTypes: \[Egress\]$' \
  'kubernetes.io/metadata.name: kube-system' 'port: 53' 'protocol: UDP' 'app: robotelos-conversation-db' 'port: 5432' \
  'cidr: 10\.30\.0\.0/16' 'port: 11434' 'kubernetes.io/metadata.name: mcp' 'port: https'; do
  has "${policy}" "${want}" || fail "the engine's egress policy lacks ${want}"
done
[ "$(grep -c '^    - ' <<<"${policy}")" -eq 4 ] || fail "the engine's egress policy has not exactly the rules DNS, database, model server and MCP servers"
kubeconform -strict -summary -ignore-missing-schemas - >/dev/null <<<"${mcp}" || fail "the engine with MCP egress does not render valid Kubernetes"
helm lint "${data}" "${mcp_args[@]}" >/dev/null || fail "robotelos-data does not lint with the engine's MCP egress"
has "$(helm template robotelos-data "${data}" "${mcp_args[@]}" --set 'engine.mcp.allowRanges=null' --set engine.mcp.allowHTTP=false \
  --set 'engine.mcp.targets={https://mcp.example.com}' -s templates/engine.yaml)" 'MCP_EGRESS_ALLOW' \
  && fail "without allowRanges and allowHTTP the engine still gets their settings"
pass "with engine.mcp.enabled the engine gets its targets, and its egress is DNS and the listed rules alone"
mcp_refuses() { # message, helm template arguments...
  local want="$1" out; shift
  if out="$(helm template x "${data}" "$@" 2>&1)"; then fail "the engine's MCP egress renders although: ${want}"; fi
  has "${out}" "${want}" || fail "the engine's MCP egress is refused without the message '${want}': ${out}"
}
rule_json() { printf '[{"to":[%s],"ports":[%s]}]' "$1" "$2"; }
mcp_refuses 'engine.mcp.enabled needs engine.enabled' "${gw_args[@]}" "${mcp_args[@]:${#eng_args[@]}}"
mcp_refuses 'engine.mcp.enabled needs gateway.enabled' "${data_args[@]}" "${mcp_args[@]:${#eng_args[@]}}" --set engine.enabled=true --set engine.models.ollamaURL=http://o:1
mcp_refuses 'engine.mcp.enabled is not supported with engine.envFrom' "${mcp_args[@]}" --set 'engine.envFrom[0].secretRef.name=engine-settings'
mcp_refuses 'engine.mcp.enabled is for development only' "${mcp_args[@]}" --set gateway.environment=stg
mcp_refuses 'engine.mcp.enabled cannot be used with gateway.externalConfig' "${mcp_args[@]}" --set gateway.externalConfig=true --set 'gateway.envFrom[0].configMapRef.name=gateway-settings'
mcp_refuses 'engine.mcp.targets is required' "${mcp_args[@]}" --set 'engine.mcp.targets=null'
for kind in databaseEgress modelEgress serverEgress; do
  mcp_refuses "engine.mcp.networkPolicy.${kind} is required" "${mcp_args[@]}" --set "engine.mcp.networkPolicy.${kind}=null"
done
mcp_refuses 'engine.mcp.networkPolicy.extraEgress is required with profiling.enabled' "${mcp_args[@]}" --set profiling.enabled=true --set profiling.pyroscopeURL=http://p:4040
helm template x "${data}" "${mcp_args[@]}" --set profiling.enabled=true --set profiling.pyroscopeURL=http://p:4040 \
  --set-json "engine.mcp.networkPolicy.extraEgress=$(rule_json '{"ipBlock":{"cidr":"10.40.0.0/16"}}' '{"port":4040,"protocol":"TCP"}')" >/dev/null \
  || fail "the engine's MCP egress does not render with profiling and its extra egress"
port='{"port":443,"protocol":"TCP"}'
for open in "no to:[{\"ports\":[${port}]}]" "empty to:[{\"to\":[],\"ports\":[${port}]}]" \
  "no ports:[{\"to\":[{\"ipBlock\":{\"cidr\":\"10.0.0.0/8\"}}]}]" "empty ports:$(rule_json '{"ipBlock":{"cidr":"10.0.0.0/8"}}' '')" \
  "a port entry without a port:$(rule_json '{"ipBlock":{"cidr":"10.0.0.0/8"}}' '{"protocol":"TCP"}')" \
  "an endPort:$(rule_json '{"ipBlock":{"cidr":"10.0.0.0/8"}}' '{"port":443,"endPort":8443,"protocol":"TCP"}')" \
  "an empty peer:$(rule_json '{}' "${port}")" \
  "an empty namespaceSelector:$(rule_json '{"namespaceSelector":{}}' "${port}")" \
  "an empty podSelector:$(rule_json '{"podSelector":{}}' "${port}")" \
  "two empty selectors:$(rule_json '{"namespaceSelector":{"matchLabels":{}},"podSelector":{"matchExpressions":[]}}' "${port}")" \
  "an ipBlock without a cidr:$(rule_json '{"ipBlock":{}}' "${port}")" \
  "an ipBlock without a prefix length:$(rule_json '{"ipBlock":{"cidr":"10.0.0.1"}}' "${port}")" \
  "every IPv4 address:$(rule_json '{"ipBlock":{"cidr":"0.0.0.0/0"}}' "${port}")" \
  "half of IPv4:$(rule_json '{"ipBlock":{"cidr":"0.0.0.0/1"}}' "${port}")" \
  "a /7:$(rule_json '{"ipBlock":{"cidr":"10.0.0.0/7"}}' "${port}")" \
  "every IPv6 address:$(rule_json '{"ipBlock":{"cidr":"::/0"}}' "${port}")" \
  "half of IPv6:$(rule_json '{"ipBlock":{"cidr":"::/1"}}' "${port}")" \
  "a /15 of IPv6:$(rule_json '{"ipBlock":{"cidr":"2001::/15"}}' "${port}")"; do
  rule="${open#*:}"
  for kind in databaseEgress modelEgress serverEgress extraEgress; do
    mcp_refuses "engine.mcp.networkPolicy.${kind} has an open rule" "${mcp_args[@]}" --set-json "engine.mcp.networkPolicy.${kind}=${rule}"
  done
done
for open in "an empty peer:{\"to\":[{}],\"ports\":[{\"port\":53,\"protocol\":\"UDP\"}]}" \
  "no ports:{\"to\":[{\"namespaceSelector\":{\"matchLabels\":{\"kubernetes.io/metadata.name\":\"kube-system\"}}}],\"ports\":null}" \
  "every IPv4 address:{\"to\":[{\"ipBlock\":{\"cidr\":\"0.0.0.0/0\"}}],\"ports\":[{\"port\":53,\"protocol\":\"UDP\"}]}"; do
  mcp_refuses 'engine.mcp.networkPolicy.dnsEgress has an open rule' "${mcp_args[@]}" --set-json "engine.mcp.networkPolicy.dnsEgress=${open#*:}"
done
# Only known forms pass: a to entry of ipBlock alone or of selectors that each restrict by themselves, and a cidr that
# is a plain IPv4 range or a global unicast or unique local IPv6 range. Mapped, NAT64, 6to4, Teredo and link-local
# ranges, which reach other addresses than they show, are refused.
for open in '::ffff:0.0.0.0/96' '::/96' '0:0:0:0:0:ffff:0:0/96' '64:ff9b::/96' '64:ff9b:1::/48' '2002::/16' \
  '010.0.0.0/8' '10.0.0.0/08' 'fe80::/64' '2::/16' '2001:db8::1.2.3.4/96' '256.0.0.0/8' '2001::/32' '2001:0::/32' \
  '2001:0000::/32' '2001:0:1::/48' 'FE80::/16' '10.0.0.0/33' '2001:db8::/129' '2001:db8::/016'; do
  mcp_refuses 'engine.mcp.networkPolicy.serverEgress has an open rule' "${mcp_args[@]}" \
    --set-json "engine.mcp.networkPolicy.serverEgress=$(rule_json "{\"ipBlock\":{\"cidr\":\"${open}\"}}" "${port}")"
done
ns='"namespaceSelector":{"matchLabels":{"kubernetes.io/metadata.name":"mcp"}}'
for open in "a cidr that is no string:{\"ipBlock\":{\"cidr\":10}}" \
  "an empty namespaceSelector beside a restrictive podSelector:{\"namespaceSelector\":{},\"podSelector\":{\"matchLabels\":{\"app\":\"x\"}}}" \
  "a null podSelector beside a restrictive namespaceSelector:{${ns},\"podSelector\":null}" \
  "DoesNotExist:{\"podSelector\":{\"matchExpressions\":[{\"key\":\"app\",\"operator\":\"DoesNotExist\"}]}}" \
  "NotIn:{\"podSelector\":{\"matchExpressions\":[{\"key\":\"app\",\"operator\":\"NotIn\",\"values\":[\"x\"]}]}}" \
  "Exists:{\"podSelector\":{\"matchExpressions\":[{\"key\":\"app\",\"operator\":\"Exists\"}]}}" \
  "In without values:{\"podSelector\":{\"matchExpressions\":[{\"key\":\"app\",\"operator\":\"In\",\"values\":[]}]}}" \
  "an unknown key:{${ns},\"nodeSelector\":{\"matchLabels\":{\"a\":\"b\"}}}" \
  "an ipBlock beside a selector:{\"ipBlock\":{\"cidr\":\"10.0.0.0/8\"},${ns}}"; do
  mcp_refuses 'engine.mcp.networkPolicy.serverEgress has an open rule' "${mcp_args[@]}" \
    --set-json "engine.mcp.networkPolicy.serverEgress=$(rule_json "${open#*:}" "${port}")"
done
for closed in '{"ipBlock":{"cidr":"fd00:1234::/32"}}' '{"ipBlock":{"cidr":"2001:db8::/32"}}' '{"ipBlock":{"cidr":"10.0.0.0/8"}}' \
  '{"ipBlock":{"cidr":"192.168.1.7/32"}}' '{"ipBlock":{"cidr":"2a01:4f8::/32"}}' \
  '{"namespaceSelector":{"matchExpressions":[{"key":"kubernetes.io/metadata.name","operator":"In","values":["mcp"]}]}}' \
  '{"namespaceSelector":{"matchLabels":{"team":"mcp"}},"podSelector":{"matchLabels":{"app":"mcp"}}}'; do
  helm template x "${data}" "${mcp_args[@]}" --set-json "engine.mcp.networkPolicy.serverEgress=$(rule_json "${closed}" "${port}")" >/dev/null \
    || fail "the engine's MCP egress refuses the closed peer ${closed}"
done
pass "engine.mcp.enabled is refused without the engine, the gateway, development or its required values, and an open egress rule is refused"

# Released agents in the gateway (docs/architecture/design-released-agents-answer-chat.md): off by default. With an
# environment, the gateway reads the data database as svc_gateway, whose URL comes from the secret, never from the chart.
for rendered in "${gw}" "${eng}" "${rs}"; do
  has "${rendered}" 'ROBOTELOS_GATEWAY_DATA_URL|wait-for-data-database|checksum/released-agents' && fail "without gateway.releasedAgents.environment the chart renders a part of released agents"
done
ra_args=("${eng_args[@]}" --set releaseStore.dev=true --set gateway.releasedAgents.environment=dev)
refuses() { # message, helm template arguments...
  local want="$1" out; shift
  if out="$(helm template x "${data}" "$@" 2>&1)"; then fail "released agents render although: ${want}"; fi
  has "${out}" "${want}" || fail "released agents are refused without the message '${want}': ${out}"
}
refuses 'gateway.releasedAgents.environment needs releaseStore.dev' "${eng_args[@]}" --set gateway.releasedAgents.environment=dev
refuses 'gateway.releasedAgents.environment needs engine.enabled' "${gw_args[@]}" --set releaseStore.dev=true --set gateway.releasedAgents.environment=dev
refuses 'gateway.releasedAgents.environment cannot be used with engine.envFrom' "${ra_args[@]}" --set 'engine.envFrom[0].secretRef.name=engine-settings'
refuses 'gateway.releasedAgents.environment cannot be used with gateway.externalConfig' "${ra_args[@]}" --set gateway.externalConfig=true --set 'gateway.envFrom[0].configMapRef.name=gateway-settings'
refuses 'gateway.releasedAgents.environment must equal gateway.environment' "${ra_args[@]}" --set gateway.releasedAgents.environment=stg
ra="$(helm template robotelos-data "${data}" "${ra_args[@]}")"
ra_gw="$(helm template robotelos-data "${data}" "${ra_args[@]}" -s templates/gateway.yaml)"
has "${ra_gw}" 'name: ROBOTELOS_GATEWAY_ENVIRONMENT, value: "dev"' || fail "gateway.releasedAgents.environment does not reach the gateway"
grep -A1 -E 'name: ROBOTELOS_GATEWAY_DATA_URL$' <<<"${ra_gw}" | grep -q 'valueFrom: {secretKeyRef: {name: robotelos-conversation-db, key: data-url}}' || fail "the data database URL is not a secretKeyRef to data-url"
has "${ra_gw}" 'postgres://' && fail "the chart holds a database URL as a literal"
inits="$(awk '/^      initContainers:/{f=1;next} /^      containers:/{f=0} f && /^        - name: /{print $3}' <<<"${ra_gw}" | tr '\n' ' ')"
[ "${inits}" = "wait-for-database migrate logins wait-for-data-database " ] || fail "the gateway's init containers are '${inits}', not wait-for-database, migrate, logins, wait-for-data-database"
wait="$(awk '/^        - name: wait-for-data-database$/{f=1;print;next} f && /^        - name: |^      containers:/{f=0} f' <<<"${ra_gw}")"
for want in 'allowed_subject' 'serving_releases' 'key: data-url'; do
  has "${wait}" "${want}" || fail "the wait for the data database lacks ${want}"
done
has "${ra}" '^kind: Secret' && fail "released agents add a Secret to the chart"
kubeconform -strict -summary -ignore-missing-schemas - >/dev/null <<<"${ra}" || fail "released agents do not render valid Kubernetes"
helm lint "${data}" "${ra_args[@]}" >/dev/null || fail "robotelos-data does not lint with released agents"
sum_ra() { grep -E 'checksum/released-agents' <<<"$1" || true; }
other="$(helm template robotelos-data "${data}" "${eng_args[@]}" --set releaseStore.dev=true --set gateway.releasedAgents.environment=stg --set gateway.environment=stg -s templates/gateway.yaml)"
[ -n "$(sum_ra "${ra_gw}")" ] && [ "$(sum_ra "${ra_gw}")" != "$(sum_ra "${other}")" ] || fail "the checksum of the pod does not follow gateway.releasedAgents.environment"
pass "released agents are off by default; set, the gateway reads the data database from the secret and waits for its newest migration"

# The profiles dashboard goes with the profile senders: with none, the chart renders nothing of it.
senderless="$(helm template robotelos-observability "${obs}" "${obs_args[@]}" --set-json 'profileSenders=[]')"
dash() { awk '/^  name: robotelos-grafana-dashboards$/{f=1} /^---/{f=0} f' <<<"$1"; }
sum_of() { grep -E '^ +checksum/files: [0-9a-f]{64}$' <<<"$1" | awk '{print $2}'; }
has "$(dash "${o}")" '^  profiles\.json: .*robotelos-profiles' || fail "the dashboards ConfigMap has no profiles dashboard although profiles are sent"
has "$(dash "${senderless}")" 'profiles\.json|robotelos-profiles' && fail "without profileSenders the profiles dashboard is still rendered"
has "$(dash "${senderless}")" '^  store\.json: ' || fail "without profileSenders the other dashboards are gone"
with="$(sum_of "${o}")"; without="$(sum_of "${senderless}")"
[ -n "${with}" ] && [ -n "${without}" ] && [ "${with}" != "${without}" ] || fail "the checksum annotation does not follow the profiles dashboard"
copy="$(mktemp -d)"; trap 'rm -rf "${copy}" "${pkgdir}"' EXIT
cp -R "${obs}/." "${copy}"
echo ' ' >>"${copy}/files/profiling/profiles.json"
[ "$(sum_of "$(helm template robotelos-observability "${copy}" "${obs_args[@]}")")" != "${with}" ] || fail "a changed profiles dashboard leaves the checksum annotation as it was"
[ "$(sum_of "$(helm template robotelos-observability "${copy}" "${obs_args[@]}" --set-json 'profileSenders=[]')")" = "${without}" ] || fail "without profileSenders the checksum annotation follows the profiles dashboard"
pass "the profiles dashboard and its part of the checksum are there only with profileSenders"

# The images the two charts own (ADR 0037): one registry, one tag, each image through the chart's helper. The renders turn
# on what the default render leaves out (the UI, the gateway, the engine in both modes, the development release store,
# released agents), or the check would not look at those images.
ext_args=("${data_args[@]}" --set gateway.enabled=true,gateway.externalConfig=true,engine.enabled=true
  --set 'gateway.envFrom[0].configMapRef.name=gateway-settings,engine.envFrom[0].secretRef.name=engine-settings')
images_all() { # registry, tag, helm template arguments for every render...
  local reg="$1" tag="$2"; shift 2
  check_images "control default" "$(helm template robotelos-control "${control}" "${control_args[@]}" "$@")" "${reg}" "${tag}"
  check_images "control ui" "$(helm template robotelos-control "${control}" "${control_args[@]}" --set ui.enabled=true "$@")" "${reg}" "${tag}"
  check_images "data default" "$(helm template robotelos-data "${data}" "${data_args[@]}" "$@")" "${reg}" "${tag}"
  check_images "data gateway" "$(helm template robotelos-data "${data}" "${gw_args[@]}" "$@")" "${reg}" "${tag}"
  check_images "data engine" "$(helm template robotelos-data "${data}" "${eng_args[@]}" "$@")" "${reg}" "${tag}"
  check_images "data external gateway and engine" "$(helm template robotelos-data "${data}" "${ext_args[@]}" "$@")" "${reg}" "${tag}"
  check_images "data release store" "$(helm template robotelos-data "${data}" "${rs_args[@]}" "$@")" "${reg}" "${tag}"
  check_images "data released agents" "$(helm template robotelos-data "${data}" "${ra_args[@]}" "$@")" "${reg}" "${tag}"
  check_images "data intake" "$(helm template robotelos-data "${data}" "${in_args[@]}" "$@")" "${reg}" "${tag}"
}
images_all ghcr.io/robotelos 0.0.0-dev
pass "every image the charts own is ghcr.io/robotelos/<name>:0.0.0-dev (the chart's appVersion), in every render, with no old command override"
images_all example.test/mirror 0.0.0-dev --set image.registry=example.test/mirror
for rendered in "$(helm template robotelos-control "${control}" "${control_args[@]}" --set ui.enabled=true --set image.registry=example.test/mirror)" \
  "$(helm template robotelos-data "${data}" "${ra_args[@]}" --set image.registry=example.test/mirror)"; do
  has "${rendered}" 'ghcr\.io/robotelos' && fail "image.registry leaves an image at ghcr.io/robotelos"
done
pass "image.registry moves every owned image"
images_all ghcr.io/robotelos 1.2.3 --set-string image.tag=1.2.3
pass "image.tag is the tag of every owned image"
# Precedence: component digest, component tag, image.tag, appVersion.
sha="sha256:$(printf 'a%.0s' $(seq 1 64))"
mixed="$(helm template robotelos-control "${control}" "${control_args[@]}" --set ui.enabled=true --set-string image.tag=1.2.3 --set image.mcpServer.tag=9.9.9 \
  --set "image.controlPlane.digest=${sha}" --set image.controlPlane.tag=8.8.8)"
for want in "image: \"?ghcr.io/robotelos/robotelos-control-plane@${sha}\"?" 'image: "?ghcr.io/robotelos/robotelos-mcp-server:9.9.9"?' \
  'image: "?ghcr.io/robotelos/robotelos-migrate:1.2.3"?' 'image: "?ghcr.io/robotelos/robotelos-ui:1.2.3"?'; do
  has "${mixed}" "${want}" || fail "the control chart's image precedence is wrong: no ${want}"
done
has "${mixed}" 'robotelos-control-plane:' && fail "a digest leaves a tag on the control plane image"
mixed="$(helm template robotelos-data "${data}" "${ra_args[@]}" --set-string image.tag=1.2.3 --set image.fleetAgent.tag=9.9.9 \
  --set "image.dataPlane.digest=${sha}" --set image.dataPlane.tag=8.8.8)"
for want in "image: \"?ghcr.io/robotelos/robotelos-data-plane@${sha}\"?" 'image: "?ghcr.io/robotelos/robotelos-fleet-agent:9.9.9"?' \
  'image: "?ghcr.io/robotelos/robotelos-operator:1.2.3"?' 'image: "?ghcr.io/robotelos/robotelos-migrate:1.2.3"?'; do
  has "${mixed}" "${want}" || fail "the data chart's image precedence is wrong: no ${want}"
done
has "${mixed}" 'robotelos-data-plane:' && fail "a digest leaves a tag on the data plane image"
pass "image precedence is component digest, component tag, image.tag, appVersion, in both charts"
# What packaging does: appVersion from the version, "+" written as "-" because an image tag has no "+".
for pair in "control:${control}" "data:${data}"; do
  helm package "${pair#*:}" --app-version 0.0.0-dev.3+abc1234 -d "${pkgdir}" >/dev/null
done
pkg_control="$(ls "${pkgdir}"/robotelos-control-*.tgz)"; pkg_data="$(ls "${pkgdir}"/robotelos-data-*.tgz)"
check_images "packaged control" "$(helm template robotelos-control "${pkg_control}" "${control_args[@]}" --set ui.enabled=true)" ghcr.io/robotelos 0.0.0-dev.3-abc1234
check_images "packaged data" "$(helm template robotelos-data "${pkg_data}" "${ra_args[@]}")" ghcr.io/robotelos 0.0.0-dev.3-abc1234
pass "a packaged chart's tag is its appVersion with + written as -"
for chart in "${control}" "${data}"; do
  grep -qE '^version: 0\.0\.0-dev$' "${chart}/Chart.yaml" && grep -qE '^appVersion: "0\.0\.0-dev"$' "${chart}/Chart.yaml" || fail "${chart}/Chart.yaml has not the placeholder version 0.0.0-dev"
done
pass "both charts carry the placeholder version 0.0.0-dev, which packaging replaces"
# Pull secrets go on every pod of a chart, and nowhere without being asked.
pulls="$(helm template robotelos-control "${control}" "${control_args[@]}" --set ui.enabled=true --set 'imagePullSecrets={regcred}')"
[ "$(grep -cE '^ +containers:' <<<"${pulls}")" = "$(grep -cE '^ +imagePullSecrets:' <<<"${pulls}")" ] && has "${pulls}" 'name: "?regcred' || fail "the control chart does not put imagePullSecrets on every pod"
has "${c}" 'imagePullSecrets' && fail "the control chart renders imagePullSecrets without being asked"
pulls="$(helm template robotelos-data "${data}" "${ra_args[@]}" --set 'imagePullSecrets={regcred}')"
[ "$(grep -cE '^ +containers:' <<<"${pulls}")" = "$(grep -cE '^ +imagePullSecrets:' <<<"${pulls}")" ] && has "${pulls}" 'name: "?regcred' || fail "the data chart does not put imagePullSecrets on every pod"
has "${d}" 'imagePullSecrets' && fail "the data chart renders imagePullSecrets without being asked"
pass "imagePullSecrets reach every pod of both charts, and are absent by default"
# The UI is off in published use (no UI image is released): nothing of it, not even its port or its line in the notes.
for not in robotelos-ui 'port: 3000' ROBOTELOS_WEB_ORIGIN; do
  has "${c}" "${not}" && fail "ui.enabled=false still renders ${not}"
done
# helm template does not render the notes; a client-side dry run of an install does, without a cluster.
notes="$(helm install robotelos-control "${control}" --dry-run=client "${control_args[@]}" | sed -n '/^NOTES:/,$p')"
has "${notes}" 'UI' && fail "ui.enabled=false still prints the UI in the notes"
has "${notes}" 'Fleets' || fail "the notes do not render at all"
uir="$(helm template robotelos-control "${control}" "${control_args[@]}" --set ui.enabled=true)"
for want in 'name: robotelos-ui' 'port: 3000' 'name: ROBOTELOS_WEB_ORIGIN' 'image: "?ghcr.io/robotelos/robotelos-ui:0.0.0-dev"?'; do
  has "${uir}" "${want}" || fail "ui.enabled=true renders no ${want}"
done
has "$(helm install robotelos-control "${control}" --dry-run=client "${control_args[@]}" --set ui.enabled=true | sed -n '/^NOTES:/,$p')" 'UI:' || fail "ui.enabled=true prints no UI in the notes"
pass "ui.enabled=false renders no UI, no port 3000 and no UI line; ui.enabled=true renders all three"
# Tenant usage (ADR 0041): off by default. With usage.enabled the usage role is a unit of its own, and the accounts role is told where the
# meter is; the address is required, and the token only ever comes from a secret.
has "${c}" 'robotelos-usage|ROBOTELOS_OPENMETER_URL' && fail "without usage.enabled the control plane chart renders a part of usage"
helm template x "${control}" "${control_args[@]}" --set usage.enabled=true >/dev/null 2>&1 && fail "the usage role renders without the address of OpenMeter"
usage_args=("${control_args[@]}" --set usage.enabled=true --set usage.openmeterURL=http://openmeter:8888 --set usage.tokenSecret=openmeter-token)
usage_out="$(helm template robotelos-control "${control}" "${usage_args[@]}")"
usage_dep="$(helm template robotelos-control "${control}" "${usage_args[@]}" -s templates/usage.yaml)"
has "${usage_dep}" 'name: robotelos-usage' || fail "usage.enabled renders no usage deployment"
has "${usage_dep}" 'ROBOTELOS_CONTROLPLANE_ROLES, value: "usage"' || fail "the usage deployment runs more than the usage role"
has "${usage_dep}" 'ROBOTELOS_OPENMETER_TOKEN_FILE' || fail "the token of OpenMeter is not read from a file"
has "${usage_dep}" 'ROBOTELOS_OPENMETER_TOKEN[^_]' && fail "the token of OpenMeter is passed in the environment"
has "${usage_out}" 'ROBOTELOS_OPENMETER_URL' || fail "the accounts role is not told where OpenMeter is"
printf '%s\n' "${usage_out}" | kubeconform -strict -summary -ignore-missing-schemas - >/dev/null || fail "what usage.enabled renders is not valid Kubernetes"
pass "usage.enabled adds the usage role as a unit of its own and tells the accounts role where the meter is"

# One development cluster (issue 435): the data chart with controlPlane.inCluster makes the fleet's token in its own
# namespace and publishes only its SHA-256; the control chart with devFleet.enabled registers that hash as the fleet dev
# and copies its fleet CA (the certificate alone) into the data namespace. Both switches are off by default.
# The value of one key in the rendered object of the given kind and name (the first match), without quotes.
value_of() { # rendered, kind, name, key
  awk -v kind="kind: $2" -v name="name: $3" -v key="$4:" '
    /^---/ {k=0; n=0} $0 == kind {k=1} $1 == "name:" && $0 ~ ("^  " name "$") {n=1}
    k && n && $1 == key {v=$2; gsub(/"/, "", v); print v; exit}' <<<"$1"
}
indev="$(helm template robotelos-data "${data}" --namespace robotelos-data --set controlPlane.inCluster=true 2>&1)" \
  || fail "the data chart does not render with controlPlane.inCluster=true and no address: ${indev}"
printf '%s\n' "${indev}" | kubeconform -strict -summary -ignore-missing-schemas - >/dev/null || fail "the data chart with controlPlane.inCluster=true renders invalid Kubernetes"
has "${indev}" 'name: ROBOTELOS_FLEET_ADDR, value: "robotelos-controlplane\.robotelos-control\.svc:8443"' \
  || fail "controlPlane.inCluster=true does not dial the control plane's in-cluster service on the fleet port"
token="$(value_of "${indev}" Secret robotelos-fleet-credential credential)"
[ -n "${token}" ] || fail "controlPlane.inCluster=true renders no Secret robotelos-fleet-credential with the key credential"
token="$(printf '%s' "${token}" | base64 -d)"
[[ "${token}" =~ ^[A-Za-z0-9]{32,}$ ]] || fail "the generated fleet token is not at least 32 random letters and digits"
hash="$(value_of "${indev}" ConfigMap robotelos-fleet-credential-hash credentialHash)"
[[ "${hash}" =~ ^[0-9a-f]{64}$ ]] || fail "controlPlane.inCluster=true publishes no 64-hex credentialHash in the ConfigMap robotelos-fleet-credential-hash"
[ "${hash}" = "$(printf '%s' "${token}" | openssl dgst -sha256 | sed 's/.*= //')" ] || fail "the published credentialHash is not the SHA-256 of the token"
has "${indev}" "${token}" && fail "the fleet token appears in the render outside its base64 Secret value"
[ "$(grep -c '^kind: Secret$' <<<"${indev}")" = 1 ] || fail "the data chart with controlPlane.inCluster renders another Secret than the token's"
has "${indev}" 'name: robotelos-fleet-ca$' && fail "the data chart renders the fleet CA, which the control chart copies"
bad="$(grep -hE '^  namespace: ' <<<"${indev}" | grep -v 'robotelos-data' || true)"
[ -z "${bad}" ] || fail "the data chart with controlPlane.inCluster names another namespace: ${bad}"
pass "controlPlane.inCluster=true renders without an address or a CA: the in-cluster address, the token Secret and only its hash"
indev="$(helm template robotelos-data "${data}" --namespace robotelos-data --set controlPlane.inCluster=true --set controlPlane.namespace=ctl)"
has "${indev}" 'value: "robotelos-controlplane\.ctl\.svc:8443"' || fail "controlPlane.namespace does not move the in-cluster address"
indev="$(helm template robotelos-data "${data}" --namespace robotelos-data --set controlPlane.inCluster=true --set controlPlane.address=elsewhere:1)"
has "${indev}" 'value: "elsewhere:1"' || fail "a given controlPlane.address does not win over the in-cluster default"
for not in robotelos-fleet-credential-hash 'credentialHash:' 'credential:'; do
  has "${d}" "${not}" && fail "controlPlane.inCluster=false still renders ${not}"
done
pass "controlPlane.namespace moves the in-cluster address, a given address wins, and the switch off renders none of it"
dev_args=("${control_args[@]}" --set devFleet.enabled=true --set "devFleet.credentialHash=${hash}")
cdev="$(helm template robotelos-control "${control}" "${dev_args[@]}" 2>&1)" || fail "the control chart does not render with devFleet.enabled=true: ${cdev}"
printf '%s\n' "${cdev}" | kubeconform -strict -summary -ignore-missing-schemas - >/dev/null || fail "the control chart with devFleet.enabled=true renders invalid Kubernetes"
has "${cdev}" "^            - \"name=dev,class=nonprod,hash=${hash},id=\"$" \
  || fail "devFleet.enabled=true does not register the fleet dev of class nonprod with the data chart's hash"
has "${cdev}" '^            - "name=nonprod,class=nonprod,hash=00,id="$' || fail "devFleet.enabled=true drops the fleets that are listed"
# A fleet id on both sides: the control chart registers the fleet with the id its gateway names (gateway.fleetID).
cid="$(helm template robotelos-control "${control}" "${dev_args[@]}" --set devFleet.id=6f1c2b9e-3a1d-4c55-9d0e-1a2b3c4d5e6f --set "fleets[0].id=7f3d1a6b-2c4e-4d8f-8b9a-1e2f3a4b5c6d")"
has "${cid}" "^            - \"name=dev,class=nonprod,hash=${hash},id=6f1c2b9e-3a1d-4c55-9d0e-1a2b3c4d5e6f\"\$" || fail "devFleet.id does not reach the registration of the fleet dev"
has "${cid}" '^            - "name=nonprod,class=nonprod,hash=00,id=7f3d1a6b-2c4e-4d8f-8b9a-1e2f3a4b5c6d"$' || fail "fleets[].id does not reach the registration of its fleet"
helm template x "${control}" "${dev_args[@]}" --set devFleet.id=dev-1 >/dev/null 2>&1 && fail "devFleet.id renders although it is not a UUID"
helm template x "${control}" "${dev_args[@]}" --set "fleets[0].id=NONPROD" >/dev/null 2>&1 && fail "fleets[].id renders although it is not a UUID"
pass "fleets[].id and devFleet.id register a fleet with the id its gateway names, and only a lower-case UUID"
cadev="$(awk '/^---/{f=0} /^  name: robotelos-fleet-ca$/{f=1} f' <<<"${cdev}")"
has "${cadev}" '^  namespace: robotelos-data$' || fail "the fleet CA is not copied into devFleet.dataNamespace"
for not in 'tls.key' 'tls.crt' 'credential'; do has "${cadev}" "${not}" && fail "the copied fleet CA holds ${not}"; done
ca_copy="$(value_of "${cdev}" Secret robotelos-fleet-ca ca.crt)"; ca_tls="$(value_of "${cdev}" Secret robotelos-fleet-tls ca.crt)"
[ -n "${ca_copy}" ] && [ "${ca_copy}" = "${ca_tls}" ] || fail "the copied ca.crt is not the CA of robotelos-fleet-tls (one CA per render)"
printf '%s' "${ca_copy}" | base64 -d | openssl x509 -noout -subject 2>/dev/null | grep -q robotelos-fleet-ca || fail "the copied ca.crt is not the fleet CA certificate"
for not in 'name: robotelos-fleet-credential$' 'credential:' "${token}"; do
  has "${cdev}" "${not}" && fail "the control chart with devFleet.enabled renders the data plane's token (${not})"
done
has "$(helm template robotelos-control "${control}" "${dev_args[@]}" --set devFleet.dataNamespace=elsewhere)" '^  namespace: elsewhere$' \
  || fail "devFleet.dataNamespace does not move the copied CA"
pass "devFleet.enabled=true registers dev (nonprod) with the hash and copies the one fleet CA, certificate only, never the token"
for bad in '$(id)' "${hash:1}" "$(tr a-f A-F <<<"${hash}")" "${hash}0" "${hash:1}\"; DROP TABLE fleets; --"; do
  out="$(helm template robotelos-control "${control}" "${control_args[@]}" --set devFleet.enabled=true --set-string "devFleet.credentialHash=${bad}" 2>&1)" \
    && fail "devFleet.credentialHash ${bad} renders"
  has "${out}" 'devFleet: the credential hash .* is not 64 lower-case hex characters' || fail "devFleet.credentialHash ${bad} fails without the clear message: ${out}"
done
out="$(helm template robotelos-control "${control}" "${control_args[@]}" --set devFleet.enabled=true 2>&1)" && fail "devFleet.enabled=true renders without a hash"
has "${out}" 'install the robotelos-data chart first with controlPlane.inCluster=true' || fail "devFleet.enabled=true without a hash fails without naming the data chart: ${out}"
pass "devFleet.enabled=true refuses a hash that is not 64 lower-case hex, and a missing one with the data chart to install first"
# Without a fleet (the defaults: fleets [] and devFleet.enabled false) there is nothing to register: robotelos-migrate fleets
# refuses to run without --fleet (exit 2), so the chart renders no bootstrap container, or the control plane never starts.
nofleet="$(helm template robotelos-control "${control}" --namespace robotelos-control --set "fleetEndpoint.hosts={172.18.0.2}" 2>&1)" \
  || fail "the control chart does not render without a fleet: ${nofleet}"
[ -z "$(init_container bootstrap "${nofleet}")" ] || fail "the control chart without a fleet renders the bootstrap container, which exits without --fleet"
has "${nofleet}" '^ *- fleets$|\[fleets' && fail "the control chart without a fleet still runs robotelos-migrate fleets"
has "${nofleet}" 'checksum/bootstrap' && fail "the control chart without a fleet still renders the checksum of the fleet list"
pass "without a fleet the control chart renders no bootstrap container"
# Each --fleet is name=...,class=...,hash=...,id=...: a missing or empty field, or a comma in one, would register another
# fleet than the one listed or fail at start, so the chart refuses it at render. An "=" inside a value parses.
for f in name class credentialHash; do
  set_args=()
  for g in name class credentialHash; do [ "${g}" = "${f}" ] || set_args+=(--set-string "fleets[0].${g}=x"); done
  out="$(helm template x "${control}" --namespace robotelos-control --set "fleetEndpoint.hosts={172.18.0.2}" "${set_args[@]}" 2>&1)" \
    && fail "fleets[0] without ${f} renders"
  has "${out}" "fleets: fleet 0 has no ${f}" || fail "fleets[0] without ${f} fails without the clear message: ${out}"
  out="$(helm template x "${control}" --namespace robotelos-control --set "fleetEndpoint.hosts={172.18.0.2}" "${set_args[@]}" --set-string "fleets[0].${f}=" 2>&1)" \
    && fail "fleets[0] with an empty ${f} renders"
  has "${out}" "fleets: fleet 0 has no ${f}" || fail "fleets[0] with an empty ${f} fails without the clear message: ${out}"
  out="$(helm template x "${control}" --namespace robotelos-control --set "fleetEndpoint.hosts={172.18.0.2}" "${set_args[@]}" --set-string "fleets[0].${f}=a\\,b" 2>&1)" \
    && fail "fleets[0] with a comma in ${f} renders"
  has "${out}" "fleets: the ${f} .* of fleet 0 contains a comma" || fail "fleets[0] with a comma in ${f} fails without the clear message: ${out}"
done
out="$(helm template x "${control}" --namespace robotelos-control --set "fleetEndpoint.hosts={172.18.0.2}" --set-string "fleets[0].name=a=b" \
  --set-string fleets[0].class=nonprod --set-string fleets[0].credentialHash=00 2>&1)" || fail "fleets[0] with an = in its name does not render: ${out}"
has "${out}" '^            - "name=a=b,class=nonprod,hash=00,id="$' || fail "fleets[0] with an = in its name does not reach its --fleet"
pass "fleets[] refuses a missing or empty name, class or credentialHash and a comma in one; an = inside a value renders"
for not in 'name: robotelos-fleet-ca$' '"name=dev,'; do
  has "${c}" "${not}" && fail "devFleet.enabled=false still renders ${not}"
done
mask_random() { sed -E 's/^( *(ca\.crt|tls\.crt|tls\.key|signing-key|credential-key):).*/\1 RANDOM/'; }
[ "$(helm template robotelos-control "${control}" "${control_args[@]}" --set devFleet.enabled=false | mask_random)" = "$(mask_random <<<"${c}")" ] \
  || fail "devFleet.enabled=false does not render what the defaults render"
[ "$(helm template robotelos-data "${data}" "${data_args[@]}" --set controlPlane.inCluster=false)" = "${d}" ] \
  || fail "controlPlane.inCluster=false does not render what the defaults render"
pass "with both switches off the charts render no dev fleet, no CA copy and no token, exactly as by default"

# Shutdown budget (docs/architecture/lock-and-shutdown-audit.md): Kubernetes must not SIGKILL a pod before its own bounded
# drain ends. The longest role bound is the gateway's 30 s drain plus 5 s telemetry flush, so the data plane gets 60 s and the
# control plane 45 s. Every Robotelos Deployment of the data chart and the control plane Deployment set it explicitly; the
# default of 30 s is too short. (Keycloak, the MCP server and the UI are not part of this budget.)
count_of() { grep -cE "^[[:space:]]+terminationGracePeriodSeconds: $2\$" <<<"$1" || true; }
deployments_of() { grep -c '^kind: Deployment' <<<"$1" || true; }
[ "$(count_of "${c}" 45)" -eq 1 ] || fail "robotelos-control: the control plane pod does not set terminationGracePeriodSeconds: 45 exactly once"
[ "$(deployments_of "${d}")" -ge 1 ] && [ "$(count_of "${d}" 60)" -eq "$(deployments_of "${d}")" ] || fail "robotelos-data: every rendered Deployment must set terminationGracePeriodSeconds: 60 (it has $(deployments_of "${d}") deployments, $(count_of "${d}" 60) set it)"
pass "the control plane and data plane pods set terminationGracePeriodSeconds above their shutdown bounds"


# Shutdown bounds of the control plane (issue #216): every bound and the grace period reach the process as env vars, and the
# longest role (its bounds added up; the roles stop in parallel) plus the telemetry flush and the fixed 10 s margin of the
# process fit the grace period. The process refuses to start otherwise; this catches a chart default that would.
env_of() { grep -E "name: $2, value:" <<<"$1" | sed -E 's/.*value: "?([^"}]*)"?}.*/\1/' | head -n1; }
ms_of() { # a Go duration of the form <n>s or <n>ms -> milliseconds
  [[ "$1" =~ ^[0-9]+(ms|s)$ ]] || fail "shutdown bound \"$1\" is not a whole number of seconds or milliseconds such as 10s or 500ms; the process takes any Go duration, but this check reads only <n>s and <n>ms, so write the value that way"
  case "$1" in *ms) echo "$(( 10#${1%ms} ))" ;; *) echo "$(( 10#${1%s} * 1000 ))" ;; esac
}
shutdown_budget() { # label, rendered
  # Every ROBOTELOS_SHUTDOWN_* env var the template renders, by name; an unknown one fails, so a new bound is not ignored.
  local r="$2" n v line; declare -A b
  while IFS= read -r line; do
    n="$(sed -E 's/.*name: ROBOTELOS_SHUTDOWN_([A-Z_]+), value:.*/\1/' <<<"${line}")"
    v="$(sed -E 's/.*value: "?([^"}]*)"?}.*/\1/' <<<"${line}")"
    case "${n}" in
      ACCOUNTS_HTTP_TIMEOUT|NATIVE_GRPC_TIMEOUT|CLOSE_TIMEOUT|FLEETS_GRPC_TIMEOUT|FLEETS_HTTP_TIMEOUT|TELEMETRY_TIMEOUT|READINESS_DELAY) ;;
      *) fail "$1: the control plane gets ROBOTELOS_SHUTDOWN_${n}, which this check does not count in the budget" ;;
    esac
    [ -z "${b[${n}]+set}" ] || fail "$1: ROBOTELOS_SHUTDOWN_${n} is rendered twice"
    # 0 turns the readiness delay off (the process takes it, and exempts it from the 100ms minimum).
    if [ "${n}" = READINESS_DELAY ] && [ "${v}" = 0 ]; then b[${n}]=0; continue; fi
    b[${n}]="$(ms_of "${v}")" || exit 1 # the subshell of $(...) does not inherit set -e
  done < <(grep -E 'name: ROBOTELOS_SHUTDOWN_[A-Z_]+, value:' <<<"${r}")
  for n in ACCOUNTS_HTTP_TIMEOUT NATIVE_GRPC_TIMEOUT CLOSE_TIMEOUT FLEETS_GRPC_TIMEOUT FLEETS_HTTP_TIMEOUT TELEMETRY_TIMEOUT READINESS_DELAY; do
    [ -n "${b[${n}]+set}" ] || fail "$1: the control plane gets no ROBOTELOS_SHUTDOWN_${n}"
  done
  local grace; grace="$(env_of "${r}" ROBOTELOS_TERMINATION_GRACE_PERIOD_SECONDS)"
  [ -n "${grace}" ] || fail "$1: the control plane gets no ROBOTELOS_TERMINATION_GRACE_PERIOD_SECONDS"
  [ "$(count_of "${r}" "${grace}")" -eq 1 ] || fail "$1: ROBOTELOS_TERMINATION_GRACE_PERIOD_SECONDS=${grace} is not the pod's terminationGracePeriodSeconds"
  # The readiness delay runs before the accounts HTTP Shutdown, so it counts for accounts only.
  local accounts=$(( b[READINESS_DELAY] + b[ACCOUNTS_HTTP_TIMEOUT] + b[NATIVE_GRPC_TIMEOUT] + b[CLOSE_TIMEOUT] ))
  local fleets=$(( b[FLEETS_GRPC_TIMEOUT] + b[FLEETS_HTTP_TIMEOUT] + b[CLOSE_TIMEOUT] ))
  local longest=$(( accounts > fleets ? accounts : fleets ))
  echo $(( longest + b[TELEMETRY_TIMEOUT] + 10000 )) $(( grace * 1000 ))
}
# The default: accounts 3+10+8+5 = 26 s (fleets 25 s), telemetry 5 s, margin 10 s: 41 of 45 s.
budget="$(shutdown_budget "robotelos-control" "${c}")"; read -r need have <<<"${budget}"
[ "${need}" -le "${have}" ] || fail "robotelos-control: the shutdown bounds need ${need} ms, more than the grace period of ${have} ms"
[ "${need}" -eq 41000 ] && [ "${have}" -eq 45000 ] || fail "robotelos-control: the default shutdown budget is ${need} of ${have} ms, want the approved 41000 of 45000"
[ "$(env_of "${c}" ROBOTELOS_SHUTDOWN_READINESS_DELAY)" = 3s ] || fail "robotelos-control: ROBOTELOS_SHUTDOWN_READINESS_DELAY is \"$(env_of "${c}" ROBOTELOS_SHUTDOWN_READINESS_DELAY)\", want the chart default 3s"
budget="$(shutdown_budget "raised" "$(helm template robotelos-control "${control}" "${control_args[@]}" --set shutdown.fleetsHTTPTimeout=20s --set terminationGracePeriodSeconds=55)")"; read -r need have <<<"${budget}"
[ "${need}" -eq 50000 ] && [ "${have}" -eq 55000 ] || fail "raised: the values do not reach the env vars (${need} of ${have} ms, want 50000 of 55000)"
budget="$(shutdown_budget "too long" "$(helm template robotelos-control "${control}" "${control_args[@]}" --set shutdown.accountsHTTPTimeout=30s)")"; read -r need have <<<"${budget}"
[ "${need}" -gt "${have}" ] || fail "too long: a budget of ${need} ms over ${have} ms is not detected"
# The delay alone can push the budget over: 20s makes accounts 43 s, so 58 of 45.
budget="$(shutdown_budget "delay too long" "$(helm template robotelos-control "${control}" "${control_args[@]}" --set shutdown.readinessDelay=20s)")"; read -r need have <<<"${budget}"
[ "${need}" -gt "${have}" ] || fail "delay too long: a budget of ${need} ms over ${have} ms is not detected"
pass "the control plane gets every shutdown bound and the grace period, and the default budget of 41 s fits 45 s"
# The readiness delay reaches the process as given: an override (a template that hard-codes 3s fails here) and 0, which
# turns the pause off and must not become the default (Helm's `default` treats 0 as unset).
delay_set="$(helm template robotelos-control "${control}" "${control_args[@]}" --set shutdown.readinessDelay=5s)"
[ "$(env_of "${delay_set}" ROBOTELOS_SHUTDOWN_READINESS_DELAY)" = 5s ] || fail "readinessDelay=5s: ROBOTELOS_SHUTDOWN_READINESS_DELAY is \"$(env_of "${delay_set}" ROBOTELOS_SHUTDOWN_READINESS_DELAY)\", want 5s"
budget="$(shutdown_budget "delay 5s" "${delay_set}")"; read -r need have <<<"${budget}"
[ "${need}" -eq 43000 ] || fail "readinessDelay=5s: the budget is ${need} ms, want 43000 (accounts 5+10+8+5, telemetry 5, margin 10)"
delay_off="$(helm template robotelos-control "${control}" "${control_args[@]}" --set shutdown.readinessDelay=0)"
[ "$(env_of "${delay_off}" ROBOTELOS_SHUTDOWN_READINESS_DELAY)" = 0 ] || fail "readinessDelay=0: ROBOTELOS_SHUTDOWN_READINESS_DELAY is \"$(env_of "${delay_off}" ROBOTELOS_SHUTDOWN_READINESS_DELAY)\", want 0 (the pause off, not the default)"
budget="$(shutdown_budget "delay 0" "${delay_off}")"; read -r need have <<<"${budget}"
[ "${need}" -eq 40000 ] || fail "readinessDelay=0: the budget is ${need} ms, want 40000 (fleets 10+10+5 is then the longest role, telemetry 5, margin 10)"
( set +e; out="$(helm template robotelos-control "${control}" "${control_args[@]}" --set shutdown.readinessDelay=null 2>&1)"; [ $? -ne 0 ] && grep -q "shutdown.readinessDelay must be set" <<<"${out}" ) || fail "an unset shutdown.readinessDelay renders instead of failing"
pass "shutdown.readinessDelay reaches the process as given: 5s renders a 43 s budget, 0 renders 0 (40 s), unset fails"
( set +e; out="$(shutdown_budget "fractional" "$(helm template robotelos-control "${control}" "${control_args[@]}" --set shutdown.closeTimeout=1.5s)" 2>&1)"; [ $? -ne 0 ] && grep -q "shutdown bound \"1.5s\" is not a whole number" <<<"${out}" ) || fail "a fractional shutdown bound is not refused with a clear message"
pass "a shutdown bound the check cannot read (1.5s) is refused with a clear message"

# Probes of the control plane (issue #216): readiness turns 503 once the accounts role stops, liveness stays /healthz so a
# stopping pod is not restarted.
grep -A1 -E "^ +readinessProbe:" <<<"${c}" | grep -q "httpGet: {path: /readyz, port: web}" || fail "robotelos-control: the readiness probe is not /readyz"
grep -A1 -E "^ +livenessProbe:" <<<"${c}" | grep -q "httpGet: {path: /healthz, port: web}" || fail "robotelos-control: the liveness probe is not /healthz"
pass "the control plane probes readiness on /readyz and liveness on /healthz"

# Shutdown bounds of the engine (issue #216): every bound, the data-plane telemetry flush and the grace period reach the engine in
# both modes (its own env and envFrom), and the bounds plus the fixed 10 s margin fit the grace period. The engine refuses to start otherwise; this catches a chart default that would.
engine_budget() { # label, rendered engine Deployment only
  local r="$2" n v line; declare -A b
  while IFS= read -r line; do
    n="$(sed -E 's/.*name: ROBOTELOS_ENGINE_SHUTDOWN_([A-Z_]+), value:.*/\1/' <<<"${line}")"
    v="$(sed -E 's/.*value: "?([^"}]*)"?}.*/\1/' <<<"${line}")"
    case "${n}" in
      RUN_TIMEOUT|RELEASE_TIMEOUT|HEALTH_TIMEOUT|PROGRESS_TIMEOUT|CLOSE_TIMEOUT) ;;
      *) fail "$1: the engine gets ROBOTELOS_ENGINE_SHUTDOWN_${n}, which this check does not count in the budget" ;;
    esac
    [ -z "${b[${n}]+set}" ] || fail "$1: ROBOTELOS_ENGINE_SHUTDOWN_${n} is rendered twice"
    b[${n}]="$(ms_of "${v}")" || exit 1
  done < <(grep -E 'name: ROBOTELOS_ENGINE_SHUTDOWN_[A-Z_]+, value:' <<<"${r}")
  for n in RUN_TIMEOUT RELEASE_TIMEOUT HEALTH_TIMEOUT PROGRESS_TIMEOUT CLOSE_TIMEOUT; do
    [ -n "${b[${n}]+set}" ] || fail "$1: the engine gets no ROBOTELOS_ENGINE_SHUTDOWN_${n}"
  done
  local grace; grace="$(env_of "${r}" ROBOTELOS_TERMINATION_GRACE_PERIOD_SECONDS)"
  [ -n "${grace}" ] || fail "$1: the engine gets no ROBOTELOS_TERMINATION_GRACE_PERIOD_SECONDS"
  [ "$(count_of "${r}" "${grace}")" -eq 1 ] || fail "$1: ROBOTELOS_TERMINATION_GRACE_PERIOD_SECONDS=${grace} is not the pod's terminationGracePeriodSeconds"
  local tel; tel="$(env_of "${r}" ROBOTELOS_DATAPLANE_SHUTDOWN_TELEMETRY_TIMEOUT)"
  [ -n "${tel}" ] || fail "$1: the engine gets no ROBOTELOS_DATAPLANE_SHUTDOWN_TELEMETRY_TIMEOUT"
  tel="$(ms_of "${tel}")" || exit 1
  echo $(( b[RUN_TIMEOUT] + b[RELEASE_TIMEOUT] + b[HEALTH_TIMEOUT] + b[PROGRESS_TIMEOUT] + b[CLOSE_TIMEOUT] + tel + 10000 )) $(( grace * 1000 ))
}
ext_engine="$(helm template robotelos-data "${data}" "${ext_args[@]}" -s templates/dataplane.yaml)"
for render in "engine:${engdeploy}" "engine envFrom:${ext_engine}"; do
  label="${render%%:*}"
  budget="$(engine_budget "${label}" "${render#*:}")" || exit 1; read -r need have <<<"${budget}"
  [ "${need}" -eq 60000 ] && [ "${have}" -eq 60000 ] || fail "robotelos-data ${label}: the default engine shutdown budget is ${need} of ${have} ms, want the approved 60000 of 60000 exactly"
done
budget="$(engine_budget "engine raised" "$(helm template robotelos-data "${data}" "${eng_args[@]}" --set shutdown.closeTimeout=15s --set terminationGracePeriodSeconds=70 -s templates/engine.yaml)")" || exit 1; read -r need have <<<"${budget}"
[ "${need}" -eq 70000 ] && [ "${have}" -eq 70000 ] || fail "robotelos-data: raised engine bounds render ${need} of ${have} ms, want 70000 of 70000"
budget="$(engine_budget "engine too long" "$(helm template robotelos-data "${data}" "${eng_args[@]}" --set shutdown.progressTimeout=21s -s templates/engine.yaml)")" || exit 1; read -r need have <<<"${budget}"
[ "${need}" -eq 61000 ] && [ "${need}" -gt "${have}" ] || fail "robotelos-data: a 21 s progress bound in a 60 s grace period is not caught (${need} of ${have} ms)"
for v in shutdown.runTimeout shutdown.releaseTimeout shutdown.healthTimeout shutdown.progressTimeout shutdown.closeTimeout telemetry.shutdownTimeout; do
  ( set +e; out="$(helm template robotelos-data "${data}" "${eng_args[@]}" --set "${v}=null" -s templates/engine.yaml 2>&1)"; [ $? -ne 0 ] && grep -q "${v} must be set" <<<"${out}" ) || fail "an unset ${v} renders the engine instead of failing"
  ( set +e; out="$(helm template robotelos-data "${data}" "${ext_args[@]}" --set "${v}=null" -s templates/dataplane.yaml 2>&1)"; [ $? -ne 0 ] && grep -q "${v} must be set" <<<"${out}" ) || fail "an unset ${v} renders the envFrom engine instead of failing"
done
pass "the engine gets every shutdown bound, the telemetry flush and the grace period in both modes, the default budget of 60 s fits 60 s exactly, 61 s is caught, and an unset bound fails"

# Shutdown bounds of the gateway (issue #216): the grace period always reaches the gateway; the drain and close bounds are
# rendered only when set (empty leaves a gateway.envFrom value in force), else the code defaults count (drain 30 s, server
# 5 s, close 5 s, telemetry 5 s). Drain + server + close + telemetry + the fixed 15 s margin must fit the grace period; the gateway refuses to start otherwise.
gateway_budget() { # label, rendered gateway template only
  local r="$2" n v line; declare -A b=([TIMEOUT]=30000 [SERVER_TIMEOUT]=5000 [CLOSE_TIMEOUT]=5000) seen
  while IFS= read -r line; do
    n="$(sed -E 's/.*name: ROBOTELOS_GATEWAY_SHUTDOWN_([A-Z_]+), value:.*/\1/' <<<"${line}")"
    v="$(sed -E 's/.*value: "?([^"}]*)"?}.*/\1/' <<<"${line}")"
    case "${n}" in
      TIMEOUT|SERVER_TIMEOUT|CLOSE_TIMEOUT) ;;
      *) fail "$1: the gateway gets ROBOTELOS_GATEWAY_SHUTDOWN_${n}, which this check does not count in the budget" ;;
    esac
    [ -z "${seen[${n}]+set}" ] || fail "$1: ROBOTELOS_GATEWAY_SHUTDOWN_${n} is rendered twice"
    seen[${n}]=1
    b[${n}]="$(ms_of "${v}")" || exit 1
  done < <(grep -E 'name: ROBOTELOS_GATEWAY_SHUTDOWN_[A-Z_]+, value:' <<<"${r}")
  local grace; grace="$(env_of "${r}" ROBOTELOS_TERMINATION_GRACE_PERIOD_SECONDS)"
  [ -n "${grace}" ] || fail "$1: the gateway gets no ROBOTELOS_TERMINATION_GRACE_PERIOD_SECONDS"
  [ "$(count_of "${r}" "${grace}")" -eq 1 ] || fail "$1: ROBOTELOS_TERMINATION_GRACE_PERIOD_SECONDS=${grace} is not the pod's terminationGracePeriodSeconds"
  local tel=5000 t; t="$(env_of "${r}" ROBOTELOS_DATAPLANE_SHUTDOWN_TELEMETRY_TIMEOUT)"
  [ -z "${t}" ] || { tel="$(ms_of "${t}")" || exit 1; }
  echo $(( b[TIMEOUT] + b[SERVER_TIMEOUT] + b[CLOSE_TIMEOUT] + tel + 15000 )) $(( grace * 1000 ))
}
gw_ext=(--set gateway.externalConfig=true --set 'gateway.envFrom[0].configMapRef.name=gateway-settings')
gw_default="$(helm template robotelos-data "${data}" "${gw_args[@]}" -s templates/gateway.yaml)"
gw_sts="$(helm template robotelos-data "${data}" "${gw_args[@]}" --set gateway.replicas=2 -s templates/gateway.yaml)"
grep -q '^kind: StatefulSet' <<<"${gw_sts}" || fail "robotelos-data: gateway.replicas=2 does not render the StatefulSet"
gw_external="$(helm template robotelos-data "${data}" "${gw_args[@]}" "${gw_ext[@]}" -s templates/gateway.yaml)"
for render in "gateway:${gw_default}" "gateway StatefulSet:${gw_sts}" "gateway externalConfig:${gw_external}"; do
  label="${render%%:*}"
  ! grep -qE 'name: ROBOTELOS_GATEWAY_SHUTDOWN_(CLOSE_|SERVER_)?TIMEOUT, value:' <<<"${render#*:}" || fail "robotelos-data ${label}: an empty gateway shutdown bound is rendered and would override envFrom"
  budget="$(gateway_budget "${label}" "${render#*:}")" || exit 1; read -r need have <<<"${budget}"
  [ "${need}" -eq 60000 ] && [ "${have}" -eq 60000 ] || fail "robotelos-data ${label}: the default gateway shutdown budget is ${need} of ${have} ms, want the approved 60000 of 60000 exactly"
done
for extra in own externalConfig; do
  set_args=(); [ "${extra}" = own ] || set_args=("${gw_ext[@]}")
  r="$(helm template robotelos-data "${data}" "${gw_args[@]}" "${set_args[@]}" --set gateway.shutdown.drainTimeout=20s --set gateway.shutdown.closeTimeout=5s -s templates/gateway.yaml)"
  [ "$(env_of "${r}" ROBOTELOS_GATEWAY_SHUTDOWN_TIMEOUT)" = 20s ] && [ "$(env_of "${r}" ROBOTELOS_GATEWAY_SHUTDOWN_CLOSE_TIMEOUT)" = 5s ] || fail "robotelos-data gateway ${extra}: set shutdown bounds are not rendered"
  budget="$(gateway_budget "gateway set" "${r}")" || exit 1; read -r need have <<<"${budget}"
  [ "${need}" -eq 50000 ] || fail "robotelos-data gateway ${extra}: drain 20s and close 5s render a budget of ${need} ms, want 50000"
done
budget="$(gateway_budget "gateway too long" "$(helm template robotelos-data "${data}" "${gw_args[@]}" --set gateway.shutdown.drainTimeout=31s -s templates/gateway.yaml)")" || exit 1; read -r need have <<<"${budget}"
[ "${need}" -eq 61000 ] && [ "${need}" -gt "${have}" ] || fail "robotelos-data: a 31 s gateway drain in a 60 s grace period is not caught (${need} of ${have} ms)"
budget="$(gateway_budget "gateway raised" "$(helm template robotelos-data "${data}" "${gw_args[@]}" --set gateway.shutdown.drainTimeout=40s --set terminationGracePeriodSeconds=70 -s templates/gateway.yaml)")" || exit 1; read -r need have <<<"${budget}"
[ "${need}" -eq 70000 ] && [ "${have}" -eq 70000 ] || fail "robotelos-data: a 40 s gateway drain at grace 70 renders ${need} of ${have} ms, want 70000 of 70000"
[ -z "$(env_of "${gw_external}" ROBOTELOS_DATAPLANE_SHUTDOWN_TELEMETRY_TIMEOUT)" ] || fail "robotelos-data gateway externalConfig: the telemetry flush is rendered and would override envFrom"
[ "$(env_of "${gw_default}" ROBOTELOS_DATAPLANE_SHUTDOWN_TELEMETRY_TIMEOUT)" = 5s ] || fail "robotelos-data gateway: the telemetry flush 5s is not rendered"
pass "the gateway gets the grace period in every variant, its shutdown bounds only when set, the telemetry flush unless externalConfig, and the default budget of 60 s fits 60 s exactly"

echo "all chart checks passed"
