#!/usr/bin/env bash
# SPDX-FileCopyrightText: 2026 Robotelos contributors
# SPDX-License-Identifier: Apache-2.0
#
# Installs Robotelos the way a real installation is laid out, on two local kind clusters, and checks it:
#
#   robotelos-install-nonprod   namespace robotelos-control  control plane, UI, development PostgreSQL and Keycloak
#                            namespace robotelos-data     operator and fleet agent of the nonprod fleet
#                            namespace robotelos-observability  Grafana of the control plane and the gateway
#                            (and, in its Pyroscope, continuous profiles of the nonprod gateway, control plane and fleet agent)
#   robotelos-install-prod      namespace robotelos-data     operator and fleet agent of the prod fleet (no control plane)
#
# The engine, with which the gateway serves the goal agent "concierge", is installed in the nonprod cluster only, and only
# if a pod there reaches an Ollama on this host (http://host.docker.internal:11434) that holds the model qwen3:8b.
# Otherwise the gateway serves the mock agent.
#
# The control plane and the data planes are two Helm releases of two charts (deploy/helm). A fleet agent
# dials the control plane's NodePort over TLS; nothing dials into a data plane namespace.
#
#   scripts/k8s-install.sh up        load the snapshot images, create the clusters, install both charts
#   scripts/k8s-install.sh verify    check the installation (separation, fleets connected, network)
#   scripts/k8s-install.sh grant     give both fleets to every account (development: accounts are created at sign-in)
#   scripts/k8s-install.sh status    pods of both clusters
#   scripts/k8s-install.sh revoke-check  revoke a secret version end to end and check it (see the function revoke_check)
#   scripts/k8s-install.sh down      delete both clusters and the local credentials
#
# The images are the ones of the release, built locally: run `make release-snapshot` first (it builds the images
# ghcr.io/robotelos/<name>:<tag>-<arch> for the tag of `make release-env-print`, IMAGE_TAG_1; the tag follows the commit
# and the dirty state of the tree). `up` tags each as ghcr.io/robotelos/<name>:<tag>, loads it into the clusters and installs
# both charts with image.tag=<tag>, so the charts name exactly what a published installation names. One more image, outside the release set,
# ghcr.io/robotelos/robotelos-ui:<tag>, is built here, because the release publishes none (the chart's ui.enabled is set
# true for this installation), and loaded into the nonprod cluster only.
# ROBOTELOS_VERSION (for example 0.0.0-dev.61+ac78b8b): install the PUBLISHED charts and images of that version from
# ghcr.io/robotelos instead (no build, no load; the kind nodes pull them). The release publishes no UI image yet, so that
# installation has no UI. Needs only docker, kind, kubectl, helm, openssl and curl.
# ROBOTELOS_UI_SOURCE: the repository checkout whose ui/ is built into the UI image (default: this one).
set -euo pipefail

root="$(cd "$(dirname "$0")/.." && pwd)"
# ROBOTELOS_K8S_INSTALL_STATE: where the local credentials and CA files are kept (default .k8s-install; the tests set it).
state="${ROBOTELOS_K8S_INSTALL_STATE:-${root}/.k8s-install}"
nonprod=robotelos-install-nonprod
prod=robotelos-install-prod
ctx_nonprod="kind-${nonprod}"
ctx_prod="kind-${prod}"
control_ns=robotelos-control
data_ns=robotelos-data
# Fixed fleet ids on both sides: the control chart registers each fleet with its id (fleets[].id), and the gateway names
# its fleet (gateway.fleetID), because a conversation token carries the fleet id in its audience.
fleet_id_nonprod=6e2c0f5a-1b3d-4c7e-9a8f-0d1e2f3a4b5c
fleet_id_prod=7f3d1a6b-2c4e-4d8f-8b9a-1e2f3a4b5c6d
obs_ns=robotelos-observability
grafana_port="${ROBOTELOS_GRAFANA_PORT:-3330}"
ui_port="${ROBOTELOS_UI_PORT:-3100}"
keycloak_port=8081
api_port="${ROBOTELOS_API_PORT:-8444}"
web_api_port="${ROBOTELOS_WEB_API_PORT:-8090}"
mcp_port="${ROBOTELOS_MCP_PORT:-8791}"
published="${ROBOTELOS_VERSION:-}"
ui_source="${ROBOTELOS_UI_SOURCE:-${root}}"
# The agents the playground offers. Unset, `up` chooses after it has probed the model server: the goal agent concierge
# with the engine, the mock agent without it.
playground_agents="${ROBOTELOS_PLAYGROUND_AGENTS:-}"
# The model server of the engine and of the gateway's goal agent, as a pod of the cluster addresses it, and the model.
ollama_url=http://host.docker.internal:11434
engine_model=qwen3:8b

need() { command -v "$1" >/dev/null || { echo "missing required tool: $1" >&2; exit 1; }; }
say() { printf '\n== %s\n' "$*"; }
fail() { echo "FAIL: $*" >&2; exit 1; }
pass() { echo "ok:   $*"; }

registry=ghcr.io/robotelos
# The six images `make release-snapshot` builds (the UI is built here, below).
release_images=(robotelos-control-plane robotelos-data-plane robotelos-fleet-agent robotelos-operator robotelos-mcp-server robotelos-migrate)

# The tag of the snapshot images: IMAGE_TAG_1 of `make release-env-print`.
snapshot_tag() {
  local tag
  tag="$(make -s -C "${root}" release-env-print | sed -n 's/^IMAGE_TAG_1=//p')"
  [ -n "${tag}" ] || fail "make release-env-print gave no IMAGE_TAG_1"
  echo "${tag}"
}
# The platform of the kind nodes, which is the Docker host's: the suffix of the snapshot images.
node_arch() {
  case "$(docker info --format '{{.Architecture}}')" in
    x86_64|amd64) echo amd64;;
    aarch64|arm64) echo arm64;;
    *) fail "the Docker host's architecture is neither amd64 nor arm64";;
  esac
}
# Gives each snapshot image its suffix-free tag, the one the charts name. Fails clearly when one is missing.
tag_snapshot_images() { # tag, arch
  local img
  for img in "${release_images[@]}"; do
    docker image inspect "${registry}/${img}:$1-$2" >/dev/null 2>&1 \
      || fail "the image ${registry}/${img}:$1-$2 is missing: run \`make release-snapshot\` (re-run it after a commit or an edit: the tag follows commit and dirty state)"
    docker tag "${registry}/${img}:$1-$2" "${registry}/${img}:$1"
  done
}

create_cluster() { # name, extra port mappings yaml
  local name="$1" extra="$2"
  if kind get clusters | grep -qx "${name}"; then return; fi
  local cfg; cfg="$(mktemp)"
  { echo "kind: Cluster"; echo "apiVersion: kind.x-k8s.io/v1alpha4"; echo "nodes:"; echo "  - role: control-plane";
    if [ -n "${extra}" ]; then echo "    extraPortMappings:"; echo "${extra}"; fi; } >"${cfg}"
  kind create cluster --name "${name}" --config "${cfg}" --wait 120s
  rm -f "${cfg}"
}

credential() { # fleet name -> token, created once and kept in .k8s-install (ignored by git)
  mkdir -p "${state}"; chmod 700 "${state}"
  local f="${state}/$1.credential"
  [ -s "${f}" ] || { openssl rand -hex 24 >"${f}"; chmod 600 "${f}"; }
  cat "${f}"
}
# A Secret with the values base64-encoded in data:, sent to kubectl on stdin (issue #634). No value is an argument of
# any process: printf is a shell builtin, and base64 reads the value from its stdin.
apply_secret() { # kube context, namespace, name, then key value pairs
  local ctx="$1" ns="$2" name="$3" manifest
  shift 3
  manifest="$(printf '%s\n' 'apiVersion: v1' 'kind: Secret' 'metadata:' "  name: ${name}" "  namespace: ${ns}" 'type: Opaque' 'data:'
    while [ "$#" -ge 2 ]; do printf '  %s: %s\n' "$1" "$(printf '%s' "$2" | base64 | tr -d '\n')"; shift 2; done)"
  printf '%s\n' "${manifest}" | kubectl --context "${ctx}" apply -f - >/dev/null
}
# Grafana's administrator, with a password of its own; the chart holds none.
create_grafana_secret() { # kube context
  local password; password="$(credential grafana-admin)"
  kubectl --context "$1" create namespace "${obs_ns}" --dry-run=client -o yaml | kubectl --context "$1" apply -f - >/dev/null
  apply_secret "$1" "${obs_ns}" robotelos-grafana-admin admin-password "${password}"
}
# The passwords of the data database robotelos_data (engine and data chains, ADR 0013), which the gateway, the engine
# and the fleet agent share; made once and kept in .k8s-install.
create_conversation_db_secret() { # kube context
  local owner app worker engine_pw host=robotelos-conversation-db
  owner="$(credential conversation-db-owner)"; app="$(credential conversation-db-app)"; worker="$(credential conversation-db-worker)"
  engine_pw="$(credential conversation-db-engine)"
  apply_secret "$1" "${data_ns}" robotelos-conversation-db \
    owner-password "${owner}" owner-url "postgres://robotelos:${owner}@${host}:5432/robotelos_data?sslmode=disable" \
    app-password "${app}" app-url "postgres://svc_gateway:${app}@${host}:5432/robotelos_data?sslmode=disable" \
    data-url "postgres://svc_gateway:${app}@${host}:5432/robotelos_data?sslmode=disable" \
    worker-password "${worker}" worker-url "postgres://svc_gateway_worker:${worker}@${host}:5432/robotelos_data?sslmode=disable" \
    engine-password "${engine_pw}" engine-url "postgres://svc_engine_role:${engine_pw}@${host}:5432/robotelos_data?sslmode=disable"
}
# The fleet agent's data database (releaseStore.dev), on the same development PostgreSQL as the gateway's: in the nonprod
# cluster the owner is therefore the gateway database's; the prod cluster has passwords of its own. The revoker login
# (releaseStore.revoker, which `up` turns on) is the fleet agent's second login, robotelos_fleet_revoker, with a password
# of its own per fleet: it writes the secret revocations of the fleet's snapshot and may do nothing else.
create_release_db_secret() { # kube context, fleet
  local owner writer revoker host=robotelos-conversation-db
  if [ "$2" = nonprod ]; then owner="$(credential conversation-db-owner)"; else owner="$(credential "release-db-$2-owner")"; fi
  writer="$(credential "release-db-$2-writer")"; revoker="$(credential "release-db-$2-revoker")"
  apply_secret "$1" "${data_ns}" robotelos-release-db \
    owner-password "${owner}" owner-url "postgres://robotelos:${owner}@${host}:5432/robotelos_data?sslmode=disable" \
    writer-password "${writer}" writer-url "postgres://robotelos_release_writer_login:${writer}@${host}:5432/robotelos_data?sslmode=disable" \
    revoker-password "${revoker}" revoker-url "postgres://robotelos_fleet_revoker:${revoker}@${host}:5432/robotelos_data?sslmode=disable"
}
hash_of() { printf '%s' "$1" | shasum -a 256 | cut -d' ' -f1; }

# Grafana's sign-in with Keycloak. The realm's client robotelos-grafana has no secret in the realm file. `up` makes one
# (a local credential), keeps it in the Secret robotelos-grafana-sso for Grafana's pod, and sets it on the client through
# Keycloak's admin API. That Keycloak is a development one (start-dev, no storage): when its pod restarts the secret is
# gone, and `up` sets it again. The admin account is the one the control plane chart gives it (templates/keycloak.yaml).
keycloak_url="http://127.0.0.1:${keycloak_port}"
keycloak_issuer="http://keycloak.robotelos.localhost:${keycloak_port}/realms/robotelos"
keycloak_admin_user=admin
keycloak_admin_password=local-only-admin
grafana_client_id=5a0e6c1b-0c2d-4f0a-9d11-0000000000b1 # the "id" of the client in both realm files
grafana_sso_secret=robotelos-grafana-sso
# The admin token, valid for about a minute, so one is fetched for each use. Token and body travel on curl's stdin.
keycloak_admin_token() {
  printf '%s\n' "url = \"${keycloak_url}/realms/master/protocol/openid-connect/token\"" 'data-urlencode = "grant_type=password"' \
    'data-urlencode = "client_id=admin-cli"' "data-urlencode = \"username=${keycloak_admin_user}\"" \
    "data-urlencode = \"password=${keycloak_admin_password}\"" |
    curl -K - -sS --max-time 20 | sed -n 's/.*"access_token":"\([^"]*\)".*/\1/p'
}
keycloak_set_grafana_secret() { # admin token, secret -> the HTTP status (204 when Keycloak took it)
  printf '%s\n' "header = \"Authorization: Bearer $1\"" 'header = "Content-Type: application/json"' 'request = "PUT"' \
    "url = \"${keycloak_url}/admin/realms/robotelos/clients/${grafana_client_id}\"" \
    "data = \"{\\\"clientId\\\":\\\"robotelos-grafana\\\",\\\"secret\\\":\\\"$2\\\"}\"" |
    curl -K - -sS --max-time 20 -o /dev/null -w '%{http_code}'
}
# Whether Keycloak holds this secret for the client: a client_credentials request, answered by the JSON `error`. The client
# has no service account, so with the right secret Keycloak says unauthorized_client ("not enabled to retrieve service
# account"); with a wrong one it says unauthorized_client too (Keycloak 26.8.2, with HTTP 401 for both), and only the
# description tells them apart ("Invalid client or Invalid client credentials"). Prints match, mismatch or unknown.
keycloak_secret_verdict() { # secret
  local answer
  answer="$(printf '%s\n' "url = \"${keycloak_url}/realms/robotelos/protocol/openid-connect/token\"" \
    'data-urlencode = "grant_type=client_credentials"' 'data-urlencode = "client_id=robotelos-grafana"' \
    "data-urlencode = \"client_secret=$1\"" | curl -K - -sS --max-time 20 || true)"
  case "${answer}" in
    *'"error":"unauthorized_client"'*'Invalid client'*) echo mismatch;;
    *'"error":"unauthorized_client"'*'not enabled to retrieve service account'*) echo match;;
    *) echo unknown;;
  esac
}
# Sets the secret on the client, trying up to 30 times, 3 s apart (Keycloak may still be starting; each try can take longer when it hangs), and proves it.
keycloak_ensure_grafana_secret() { # secret
  local token code try
  for try in $(seq 1 30); do
    token="$(keycloak_admin_token || true)"
    if [ -n "${token}" ]; then
      code="$(keycloak_set_grafana_secret "${token}" "$1" || true)"
      if [ "${code}" = 204 ] && [ "$(keycloak_secret_verdict "$1")" = match ]; then return 0; fi
    fi
    sleep 3
  done
  return 1
}
# The Secret of Grafana's pod, with the secret in stringData on stdin: no file, no process list.
apply_grafana_sso_secret() { # secret
  printf '%s\n' 'apiVersion: v1' 'kind: Secret' 'metadata:' "  name: ${grafana_sso_secret}" "  namespace: ${obs_ns}" 'type: Opaque' \
    'stringData:' "  client-secret: \"$1\"" | kubectl --context "${ctx_nonprod}" apply -f - >/dev/null
}
grafana_sso_secret_in_cluster() { # empty when there is none
  kubectl --context "${ctx_nonprod}" -n "${obs_ns}" get secret "${grafana_sso_secret}" -o jsonpath='{.data.client-secret}' 2>/dev/null | base64 -d 2>/dev/null || true
}
# Whether Grafana's Deployment has the sign-in on, read from the cluster.
grafana_sso_enabled() {
  [ "$(kubectl --context "${ctx_nonprod}" -n "${obs_ns}" get deploy robotelos-grafana \
    -o jsonpath='{.spec.template.spec.containers[0].env[?(@.name=="GF_AUTH_GENERIC_OAUTH_ENABLED")].value}' 2>/dev/null || true)" = true ]
}

# Whether a pod of the nonprod cluster reaches the model server and the server holds the model. The pod is removed again;
# it is given 3 minutes to start (a first run pulls its image) and ends at the latest after 4.
probe_models() {
  local out
  kubectl --context "${ctx_nonprod}" -n "${data_ns}" delete pod ollama-probe --ignore-not-found >/dev/null || return 1
  out="$(MSYS_NO_PATHCONV=1 kubectl --context "${ctx_nonprod}" -n "${data_ns}" run ollama-probe --rm -i --restart=Never --quiet \
    --pod-running-timeout=3m --overrides='{"spec":{"activeDeadlineSeconds":240,"automountServiceAccountToken":false}}' \
    --image=postgres:19.0-alpine --image-pull-policy=IfNotPresent --command -- sh -c "sleep 3; wget -q -T 10 -O - ${ollama_url}/api/tags")" || return 1
  grep -qF "\"name\":\"${engine_model}\"" <<<"${out}"
}
# The name of the engine's Deployment, empty where the engine is not installed.
engine_deployment() { kubectl --context "${ctx_nonprod}" -n "${data_ns}" get deploy robotelos-engine --ignore-not-found -o name; }

psql_owner() { kubectl --context "${ctx_nonprod}" -n "${control_ns}" exec robotelos-postgres-0 -- psql -X -At -U robotelos robotelos "$@"; }

# ---- revoke-check ---------------------------------------------------------------------------------------------------
# Revokes one version of a secret end to end on the installed clusters (issue 335) and checks what that run can show:
# the control plane records the revocation (secret_revocations, outbox_events secret.revoked, audit_events secret.revoke),
# the fleet agent writes it into its data database (fleet_secret_revocations) as its revoker login and reports it, the
# control plane marks it APPLIED (secret_version_states), and `get secret` shows REVOKED within the timeout. The model and
# its version live in a TEAM account that alex creates for the run (a unique name; every run leaves one team account
# behind). Negative (acceptance 4 of issue 335): sam asks to revoke the version three times and is refused each time with
# the exact message of the server, and nothing is written: as a non-member of the team, from his own account (not
# found), and as a member with the role reporter, which does not hold models.manage.
# Not provable here: that a fleet refuses to resolve the value and that no value reaches a log, because no value ever
# reaches the fleet (the intake is not installed on kind). The in-process test runtime/controlplane/internal/e2e
# (secret_revocation_test.go, build tag integration) proves those.
# How it signs in: the dev users alex@example.test (owner) and sam@example.test of the imported realm, by a password grant
# of the client robotelos-cli, which allows none. The run allows it through Keycloak's admin API for as long as it takes
# the two tokens, then turns it off again and checks it is off; an EXIT trap does the same on any failure and fails loudly
# if Keycloak still allows it. Tokens stay in shell variables and reach curl, buf and the CLI only on stdin or in the
# environment of the CLI process (the context names the variable with --token-env), never as an argument.
# ROBOTELOS_REVOKE_ALEX_PASSWORD, ROBOTELOS_REVOKE_SAM_PASSWORD: the passwords (default: the realm file the chart imports).
# ROBOTELOS_REVOKE_TIMEOUT: seconds until REVOKED (default 120). ROBOTELOS_REVOKE_POLL_INTERVAL: seconds between reads (2).
# The tokens are taken once and never again (a new one would reopen password grants), so they must outlive the poll: the
# realm file sets no accessTokenLifespan, so an access token lives Keycloak's default of 300 s, and the run fails before
# the revoke when the time since the tokens were taken plus ROBOTELOS_REVOKE_TIMEOUT reaches that.
# ROBOTELOS_REVOKE_FLEET: nonprod (environment dev, the default) or prod (environment prod, the prod cluster).
# ROBOTELOS_CLI: the robotelos binary (default robotelos on PATH). Needs kubectl, curl, buf and the CLI; .k8s-install from up.
realm_file="${root}/deploy/helm/robotelos-control/files/robotelos-realm.json"
revoke_cli="${ROBOTELOS_CLI:-robotelos}"
revoke_token_env=ROBOTELOS_REVOKE_CHECK_TOKEN
# Keycloak's default access token lifespan in seconds; the realm file (realm_file) sets no accessTokenLifespan.
revoke_token_lifetime=300
uuid_re='^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$'
kc_cli_uuid=""
kc_changed=""
revoke_tmp=""

# A value inside a double-quoted string of a curl config.
curl_quote() { local v="${1//\\/\\\\}"; printf '%s' "${v//\"/\\\"}"; }
# The password of a seed user in the realm file the chart imports.
realm_password() { # user
  awk -v u="\"username\": \"$1\"" 'index($0, u) {f=1} f && /"value":/ {sub(/.*"value":[[:space:]]*"/, ""); sub(/".*$/, ""); print; exit}' "${realm_file}"
}
kc_find_cli_client() { # admin token -> the id of the client robotelos-cli
  printf '%s\n' "header = \"Authorization: Bearer $1\"" "url = \"${keycloak_url}/admin/realms/robotelos/clients?clientId=robotelos-cli\"" |
    curl -K - -sS --max-time 20 | grep -o '"id":"[^"]*"' | head -n 1 | sed 's/^"id":"\(.*\)"$/\1/'
}
kc_set_direct() { # admin token, true|false -> the HTTP status (204 when Keycloak took it)
  printf '%s\n' "header = \"Authorization: Bearer $1\"" 'header = "Content-Type: application/json"' 'request = "PUT"' \
    "url = \"${keycloak_url}/admin/realms/robotelos/clients/${kc_cli_uuid}\"" \
    "data = \"{\\\"clientId\\\":\\\"robotelos-cli\\\",\\\"directAccessGrantsEnabled\\\":$2}\"" |
    curl -K - -sS --max-time 20 -o /dev/null -w '%{http_code}'
}
kc_direct_state() { # admin token -> true or false, as Keycloak holds it now
  printf '%s\n' "header = \"Authorization: Bearer $1\"" "url = \"${keycloak_url}/admin/realms/robotelos/clients/${kc_cli_uuid}\"" |
    curl -K - -sS --max-time 20 | grep -o '"directAccessGrantsEnabled":[a-z]*' | head -n 1 | sed 's/.*://'
}
user_token() { # user, password -> an access token of the client robotelos-cli
  printf '%s\n' "url = \"${keycloak_url}/realms/robotelos/protocol/openid-connect/token\"" 'data-urlencode = "grant_type=password"' \
    'data-urlencode = "client_id=robotelos-cli"' "data-urlencode = \"username=$1\"" "data-urlencode = \"password=$(curl_quote "$2")\"" |
    curl -K - -sS --max-time 20 | sed -n 's/.*"access_token":"\([^"]*\)".*/\1/p'
}
# Turns password grants of robotelos-cli off again and reads them back; 0 when they are off or were never turned on.
revoke_restore_keycloak() {
  [ -n "${kc_changed}" ] || return 0
  local token
  for _ in 1 2 3; do
    token="$(keycloak_admin_token || true)"
    if [ -n "${token}" ] && [ "$(kc_set_direct "${token}" false || true)" = 204 ] && [ "$(kc_direct_state "${token}" || true)" = false ]; then
      kc_changed=""
      pass "password grants of the client robotelos-cli are off again"
      return 0
    fi
    sleep 1
  done
  return 1
}
revoke_cleanup() {
  local rc=$?
  # Nothing may interrupt the restore: a second Ctrl-C or TERM while Keycloak is put back is ignored, not obeyed.
  trap '' INT TERM
  trap - EXIT
  [ -z "${revoke_tmp}" ] || rm -rf "${revoke_tmp}"
  if ! revoke_restore_keycloak; then
    echo "FAIL: directAccessGrantsEnabled is still on for the client robotelos-cli of realm robotelos (${keycloak_url}): turn it off in Keycloak's admin console now" >&2
    rc=1
  fi
  [ "${rc}" = 0 ] || echo "revoke-check: FAIL" >&2
  exit "${rc}"
}
# INT or TERM: say so, ignore further signals, and leave through the EXIT trap, which restores Keycloak and reads it back.
revoke_interrupted() { # exit code (130 for INT, 143 for TERM)
  trap '' INT TERM
  echo "revoke-check: interrupted: turning password grants of robotelos-cli off again before exiting" >&2
  exit "$1"
}
# The robotelos CLI as the user of the token, which only this process's environment carries.
cli_as() { # token, args...
  local token="$1"; shift
  ROBOTELOS_REVOKE_CHECK_TOKEN="${token}" "${revoke_cli}" "$@"
}
# One call of the native Control API (gRPC, TLS); the bearer header and the JSON body go to buf on stdin.
control_api() { # token, Service/Method, JSON body -> the JSON answer
  printf 'Authorization: Bearer %s\n\n%s\n' "$1" "$3" |
    buf curl --schema "${root}/api/proto" --protocol grpc --cacert "${state}/api-ca.crt" -H @- -d @- \
      "https://127.0.0.1:${api_port}/robotelos.controlplane.v1.$2"
}
# Takes the two tokens and anything shaped like a JWT out of a text (a CLI error) before it is printed.
redact_tokens() { # text
  local s="$1"
  [ -z "${alex:-}" ] || s="${s//"${alex}"/<token>}"
  [ -z "${sam:-}" ] || s="${s//"${sam}"/<token>}"
  printf '%s' "${s}" | sed -E 's/eyJ[A-Za-z0-9_-]*\.[A-Za-z0-9_.-]*/<token>/g'
}
json_field() { sed -n "s/.*\"$1\":[[:space:]]*\"\([^\"]*\)\".*/\1/p" | head -n 1; } # name, JSON on stdin -> the first string value
psql_fleet() { kubectl --context "$1" -n "${data_ns}" exec robotelos-conversation-db-0 -- psql -X -At -U robotelos robotelos_data -c "$2"; }

revoke_check() {
  need kubectl; need curl; need buf; need awk; need "${revoke_cli}"
  local timeout="${ROBOTELOS_REVOKE_TIMEOUT:-120}" interval="${ROBOTELOS_REVOKE_POLL_INTERVAL:-2}" fleet="${ROBOTELOS_REVOKE_FLEET:-nonprod}"
  local env fleet_ctx alex_pw sam_pw admin alex sam alex_acct sam_acct team team_name invite accepted model model_id fleet_id version out seen deadline
  local revocations audits events applied fleet_rows audits0 events0 sam_revocations0 sam_audits0 sam_events0 tokens_at got cli_err=""
  case "${timeout}${interval}" in *[!0-9]*) fail "ROBOTELOS_REVOKE_TIMEOUT and ROBOTELOS_REVOKE_POLL_INTERVAL are whole seconds";; esac
  case "${fleet}" in nonprod) env=dev; fleet_ctx="${ctx_nonprod}";; prod) env=prod; fleet_ctx="${ctx_prod}";; *) fail "ROBOTELOS_REVOKE_FLEET is nonprod or prod, not ${fleet}";; esac
  [ -s "${state}/api-ca.crt" ] || fail "there is no ${state}/api-ca.crt: run scripts/k8s-install.sh up first"
  alex_pw="${ROBOTELOS_REVOKE_ALEX_PASSWORD:-$(realm_password alex@example.test)}"
  sam_pw="${ROBOTELOS_REVOKE_SAM_PASSWORD:-$(realm_password sam@example.test)}"
  [ -n "${alex_pw}" ] && [ -n "${sam_pw}" ] || fail "no password of alex@example.test or sam@example.test in ${realm_file}"
  trap revoke_cleanup EXIT
  trap 'revoke_interrupted 130' INT
  trap 'revoke_interrupted 143' TERM
  revoke_tmp="$(mktemp -d)"
  export ROBOTELOS_CONFIG="${revoke_tmp}/config"

  say "sign-in: password grants of robotelos-cli, on only while the tokens are taken (${keycloak_url})"
  admin="$(keycloak_admin_token || true)"
  [ -n "${admin}" ] || fail "Keycloak (${keycloak_url}) gave no admin token"
  kc_cli_uuid="$(kc_find_cli_client "${admin}" || true)"
  [ -n "${kc_cli_uuid}" ] || fail "Keycloak has no client robotelos-cli in realm robotelos"
  kc_changed=1
  [ "$(kc_set_direct "${admin}" true || true)" = 204 ] || fail "Keycloak did not allow password grants of robotelos-cli"
  tokens_at="${SECONDS}" # before the first token is asked for, so the tokens' age is never underestimated
  alex="$(user_token alex@example.test "${alex_pw}" || true)"
  [ -n "${alex}" ] || fail "no token for alex@example.test"
  sam="$(user_token sam@example.test "${sam_pw}" || true)"
  [ -n "${sam}" ] || fail "no token for sam@example.test"
  revoke_restore_keycloak || fail "directAccessGrantsEnabled is still on for robotelos-cli after the tokens were taken"
  "${revoke_cli}" context set revoke-check --api "127.0.0.1:${api_port}" --ca-file "${state}/api-ca.crt" --token-env "${revoke_token_env}" --use >/dev/null \
    || fail "robotelos context set failed"
  pass "tokens of alex@example.test and sam@example.test (kept in this shell only)"

  say "a team account of alex, a model in it, granted to the ${fleet} fleet for ${env}"
  # The first call of each user makes the user and the personal account.
  alex_acct="$(control_api "${alex}" Accounts/GetCurrentUser '{}' | json_field activeAccountId || true)"
  sam_acct="$(control_api "${sam}" Accounts/GetCurrentUser '{}' | json_field activeAccountId || true)"
  [[ "${alex_acct}" =~ ${uuid_re} ]] && [[ "${sam_acct}" =~ ${uuid_re} ]] || fail "alex or sam has no active account"
  [ "${alex_acct}" != "${sam_acct}" ] || fail "alex and sam share an account: the negative cases would prove nothing"
  # A new team account per run (accounts are not deleted here: each run leaves one behind); alex is its owner.
  team_name="revoke-check-$(date +%s)-${RANDOM}"
  team="$(cli_as "${alex}" account create "${team_name}" -o json | json_field id || true)"
  [[ "${team}" =~ ${uuid_re} ]] || fail "robotelos account create ${team_name} gave no account id"
  [ "${team}" != "${alex_acct}" ] && [ "${team}" != "${sam_acct}" ] || fail "the team account ${team} is a personal account"
  # The fleets for the new team account only, now, not by waiting for the chart's job (which grants every account). The
  # id is a uuid (checked above, and again here, right before it goes into the SQL text).
  [[ "${team}" =~ ${uuid_re} ]] || fail "the team account id is not a uuid"
  psql_owner -c "INSERT INTO fleet_account_grants (fleet_id, account_id) SELECT f.id, '${team}'::uuid FROM fleets f ON CONFLICT DO NOTHING" >/dev/null \
    || fail "could not grant the fleets to the team account ${team}"
  model="revoke-check-$(date +%s)"
  printf '%s\n' 'apiVersion: robotelos.io/v1' 'kind: Model' 'metadata:' "  name: ${model}" 'spec:' '  type: chat' '  provider: openai' \
    '  providerModelId: gpt-4.1' '  authStrategy: api_key' >"${revoke_tmp}/model.yaml"
  cli_as "${alex}" apply -f "${revoke_tmp}/model.yaml" --account "${team}" >/dev/null || fail "robotelos apply of the model ${model} in ${team} failed"
  model_id="$(cli_as "${alex}" get model "${model}" --account "${team}" -o json | json_field id || true)"
  [[ "${model_id}" =~ ^[A-Za-z0-9-]{1,128}$ ]] || fail "the model ${model} has no id"
  fleet_id="$(cli_as "${alex}" get fleets --account "${team}" -o json | tr -d '\n' | grep -o "\"id\":[[:space:]]*\"[^\"]*\",[[:space:]]*\"name\":[[:space:]]*\"${fleet}\"" | json_field id || true)"
  [[ "${fleet_id}" =~ ${uuid_re} ]] || fail "the team account ${team} has no fleet ${fleet}"
  # Only the version id is taken from the answer; the grant's token passes through the pipe and is never kept.
  version="$(control_api "${alex}" Secrets/IssueSecretIntakeGrant \
    "{\"accountId\": \"${team}\", \"fleetId\": \"${fleet_id}\", \"environment\": \"${env}\", \"secretRef\": \"secret://models/${model_id}\"}" |
    json_field versionId || true)"
  [[ "${version}" =~ ${uuid_re} ]] || fail "the intake grant for secret://models/${model_id} gave no version"
  pass "team ${team_name} (${team}), model ${model} (${model_id}), version ${version} granted to fleet ${fleet} for ${env} (no value: the intake is not installed)"

  local where="account_id = '${team}' AND version_id = '${version}'"
  count_control() { psql_owner -c "$1" || echo error; }
  # The counts a refusal must leave alone, in the team account and in sam's own account (sam asks in both).
  q_audits() { echo "SELECT count(*) FROM audit_events WHERE account_id = '$1' AND action = 'secret.revoke'"; }
  q_events() { echo "SELECT count(*) FROM outbox_events WHERE account_id = '$1' AND event_type = 'secret.revoked'"; }
  q_revocations() { echo "SELECT count(*) FROM secret_revocations WHERE account_id = '$1'"; }
  audits0="$(count_control "$(q_audits "${team}")")"
  events0="$(count_control "$(q_events "${team}")")"
  sam_revocations0="$(count_control "$(q_revocations "${sam_acct}")")"
  sam_audits0="$(count_control "$(q_audits "${sam_acct}")")"
  sam_events0="$(count_control "$(q_events "${sam_acct}")")"
  [[ "${audits0}" =~ ^[0-9]+$ ]] && [[ "${events0}" =~ ^[0-9]+$ ]] || fail "could not count the team account's audit entries and events"
  [[ "${sam_revocations0}" =~ ^[0-9]+$ ]] && [[ "${sam_audits0}" =~ ^[0-9]+$ ]] && [[ "${sam_events0}" =~ ^[0-9]+$ ]] \
    || fail "could not count sam's own account's revocations, audit entries and events"
  unchanged() { # who, what, query, want
    local now; now="$(count_control "$3")"
    [ "${now}" = "$4" ] || fail "$1 wrote although refused: $2 went from $4 to ${now}"
  }
  nothing_written() { # who was refused
    unchanged "$1" "secret_revocations of the team's version" "SELECT count(*) FROM secret_revocations WHERE ${where}" 0
    unchanged "$1" "audit_events secret.revoke of the team account" "$(q_audits "${team}")" "${audits0}"
    unchanged "$1" "outbox_events secret.revoked of the team account" "$(q_events "${team}")" "${events0}"
    unchanged "$1" "secret_revocations of sam's own account" "$(q_revocations "${sam_acct}")" "${sam_revocations0}"
    unchanged "$1" "audit_events secret.revoke of sam's own account" "$(q_audits "${sam_acct}")" "${sam_audits0}"
    unchanged "$1" "outbox_events secret.revoked of sam's own account" "$(q_events "${sam_acct}")" "${sam_events0}"
  }
  # refused WANT who args...: the CLI must fail and print exactly WANT (the CLI prints "robotelos: " CODE ": " message).
  refused() {
    local want="$1" who="$2"; shift 2
    if out="$(cli_as "$@" 2>&1)"; then fail "${who} revoked the version; want '${want}': ${out}"; fi
    case "${out}" in *"${want}"*) ;; *) fail "${who} was refused, but not with '${want}': ${out}";; esac
    nothing_written "${who}"
    pass "${who}: refused with '${want}'; no revocation, audit entry or event in the team account or sam's own"
  }

  say "negative: sam asks to revoke the team's version"
  # The texts are the server's: core.Errorf (runtime/controlplane/core/core.go:38-40) writes "<kind>: <message>",
  #   return fmt.Errorf("%w: %s", kind, fmt.Sprintf(format, args...))
  # toStatus (runtime/controlplane/platformapi/platformapi.go:230-235) passes err.Error() as the status message,
  #   return status.Error(codes.NotFound, err.Error()) ... return status.Error(codes.PermissionDenied, err.Error())
  # and the CLI prints "<code>: <message>" (apiError, runtime/app/cli/api.go:127). Secrets/RevokeSecretVersion is in no
  # API-token scope (api/scopes), so the CLI sends the identity token and the membership is looked up in the database.
  # Non-member: secrets.Revoke (runtime/controlplane/internal/secrets/secrets.go:108) checks membership first, core.Require:
  #   return Errorf(ErrForbidden, "the caller is not a member of this account")
  refused "PermissionDenied: forbidden: the caller is not a member of this account" "sam (not a member of the team)" \
    "${sam}" revoke secret "${model_id}" "${version}" --account "${team}"
  # His own account holds no such version: secrets.go:96, var errNoVersion = core.Errorf(core.ErrNotFound, "no version of this secret has this id")
  refused "NotFound: not found: no version of this secret has this id" "sam (in his own account)" \
    "${sam}" revoke secret "${model_id}" "${version}" --account "${sam_acct}"

  # The invitation token is printed once by `account invite`: it goes from the pipe into this variable and nowhere else,
  # and reaches the API only in the body on buf's stdin (invitation accept would take it as an argument).
  invite="$(cli_as "${alex}" account invite "${team}" --email sam@example.test --role reporter -o json 2>/dev/null | json_field token || true)"
  # base64url of random bytes (accounts/invitations.go:64); the length is checked apart (some regex engines stop at {,255}).
  [[ "${invite}" =~ ^[A-Za-z0-9_-]+$ ]] && [ "${#invite}" -ge 16 ] && [ "${#invite}" -le 512 ] || fail "robotelos account invite of sam@example.test as reporter gave no invitation token"
  # AcceptInvitation checks that the invitation's email is the caller's verified one (accounts/invitations.go:182).
  accepted="$(control_api "${sam}" Accounts/AcceptInvitation "{\"token\": \"${invite}\"}" 2>/dev/null | json_field id || true)"
  invite=""
  [ "${accepted}" = "${team}" ] || fail "sam could not accept the invitation to the team account ${team}"
  pass "sam accepted the invitation to the team as reporter"
  # Reporter: a member (agents.read), but only owner and maintainer hold models.manage (db/control/migrations/
  # 20261118320000_models.sql:26), which models.CredentialKind.Permission requires (runtime/controlplane/models/credential.go:25).
  # core.Require (runtime/controlplane/core/core.go:215-217):
  #   return Errorf(ErrForbidden, "the caller's role (%s) does not hold the permission %s", role, perm)
  refused "PermissionDenied: forbidden: the caller's role (reporter) does not hold the permission models.manage" "sam (reporter of the team)" \
    "${sam}" revoke secret "${model_id}" "${version}" --account "${team}"

  say "alex (owner of the team) revokes the version with the robotelos CLI"
  # The poll uses alex's token until the deadline, and no new token is taken: fail now, before anything is revoked, if
  # the token would expire before the poll ends.
  [ $((SECONDS - tokens_at + timeout)) -lt "${revoke_token_lifetime}" ] \
    || fail "the tokens were taken $((SECONDS - tokens_at)) s ago; with ROBOTELOS_REVOKE_TIMEOUT=${timeout} the poll would outlast the access tokens (${revoke_token_lifetime} s, Keycloak's default: the realm file sets no accessTokenLifespan); lower ROBOTELOS_REVOKE_TIMEOUT"
  out="$(cli_as "${alex}" revoke secret "${model_id}" "${version}" --account "${team}")" || fail "robotelos revoke secret failed"
  case "${out}" in *"${version}"*) ;; *) fail "robotelos revoke secret did not name the version: ${out}";; esac
  deadline=$((SECONDS + timeout))
  while :; do
    seen=""
    if got="$(cli_as "${alex}" get secret "${model_id}" --account "${team}" 2>&1)"; then
      seen="$(printf '%s\n' "${got}" | awk -v v="${version}" -v e="${env}" '$1 == v && $2 == e {print $3}')"
    else
      cli_err="$(redact_tokens "$(printf '%s\n' "${got}" | tail -n 3)")"
    fi
    [ "${seen}" != REVOKED ] || break
    [ "${SECONDS}" -lt "${deadline}" ] || fail "version ${version} is not REVOKED within ${timeout} s (last state: ${seen:-none}; last CLI error: ${cli_err:-none}); the fleet agent's log: kubectl --context ${fleet_ctx} -n ${data_ns} logs deploy/robotelos-fleet-agent"
    sleep "${interval}"
  done
  pass "get secret shows the version REVOKED within ${timeout} s"

  say "what the databases hold (counts only)"
  revocations="$(count_control "SELECT count(*) FROM secret_revocations WHERE ${where}")"
  audits="$(count_control "SELECT count(*) FROM audit_events WHERE account_id = '${team}' AND action = 'secret.revoke'")"
  events="$(count_control "SELECT count(*) FROM outbox_events WHERE account_id = '${team}' AND event_type = 'secret.revoked'")"
  applied="$(count_control "SELECT count(*) FROM secret_version_states WHERE ${where} AND fleet_id = '${fleet_id}' AND state = 'APPLIED'")"
  fleet_rows="$(psql_fleet "${fleet_ctx}" "SELECT count(*) FROM fleet_secret_revocations WHERE ${where}" || echo error)"
  [ "${revocations}" = 1 ] || fail "secret_revocations holds ${revocations} rows of the version, want 1"
  [ "${audits}" = $((audits0 + 1)) ] || fail "audit_events secret.revoke went from ${audits0} to ${audits}, want one more"
  [ "${events}" = $((events0 + 1)) ] || fail "outbox_events secret.revoked went from ${events0} to ${events}, want one more"
  [ "${applied}" = 1 ] || fail "secret_version_states has ${applied} APPLIED rows of the version for fleet ${fleet}, want 1"
  [ "${fleet_rows}" = 1 ] || fail "fleet_secret_revocations in ${fleet_ctx} holds ${fleet_rows} rows of the version, want 1"
  pass "control plane: 1 revocation, 1 more audit entry and outbox event, the fleet's state APPLIED; fleet ${fleet}: 1 revocation row"

  say "revoke-check: PASS"
  echo "proven:      a revoke by the team's owner through the Control API (CLI) is recorded, audited and published; the ${fleet}"
  echo "             fleet agent wrote the revocation into its data database as its revoker login and reported it APPLIED;"
  echo "             get secret shows REVOKED"
  echo "negative:    the server refuses, with its exact message, and writes no revocation, audit entry or event, when a user"
  echo "             is not a member of the account (PermissionDenied), asks in his own account, which has no such version"
  echo "             (NotFound), or is a member whose role (reporter) lacks models.manage (PermissionDenied)"
  echo "left behind: the team account ${team_name} (${team}), with sam as reporter"
  echo "NOT provable on this cluster: that the fleet refuses to resolve the value, and that no value reaches a log (no value"
  echo "             reaches the fleet: the intake is not installed on kind). runtime/controlplane/internal/e2e proves those in process."
  echo "verified so far against stubs only (scripts/k8s-install_test.sh) until a live run on the kind clusters confirms it"
}

# Sourced (scripts/k8s-install_test.sh calls the secret functions), the script only defines its functions.
[ "${BASH_SOURCE[0]}" = "$0" ] || return 0

case "${1:-}" in
up)
  need docker; need kind; need kubectl; need helm; need openssl; need curl
  [ -n "${published}" ] || { need go; need make; }
  previous="$(kubectl config current-context 2>/dev/null || true)"
  trap 'if [ -n "${previous}" ]; then kubectl config use-context "${previous}" >/dev/null 2>&1 || true; fi' EXIT

  say "images"
  if [ -n "${published}" ]; then
    echo "published version ${published}: the charts and images come from ghcr.io/robotelos (no local build, no UI: the release publishes no UI image yet)"
    chart_control="oci://${registry}/charts/robotelos-control"; chart_data="oci://${registry}/charts/robotelos-data"
    chart_version=(--version "${published}"); image_args=(); ui_on=false; ui_deploy=""; owned_images=()
  else
    tag="$(snapshot_tag)"; arch="$(node_arch)"
    echo "snapshot tag ${tag}, nodes ${arch}"
    tag_snapshot_images "${tag}" "${arch}"
    chart_control="${root}/deploy/helm/robotelos-control"; chart_data="${root}/deploy/helm/robotelos-data"
    chart_version=(); image_args=(--set-string "image.tag=${tag}" --set ui.enabled=true); ui_on=true; ui_deploy="deploy/robotelos-ui"
  fi
  # Keycloak and PostgreSQL are pulled by the cluster itself: kind cannot import a multi-platform image from a
  # containerd image store, and only the images the release builds and the UI image need loading.
  if [ "${ui_on}" = true ]; then owned_images=(); for img in "${release_images[@]}"; do owned_images+=("${registry}/${img}:${tag}"); done; fi

  say "clusters"
  create_cluster "${nonprod}" "      - {containerPort: 30000, hostPort: ${ui_port}, listenAddress: \"127.0.0.1\"}
      - {containerPort: 30081, hostPort: ${keycloak_port}, listenAddress: \"127.0.0.1\"}
      - {containerPort: 30444, hostPort: ${api_port}, listenAddress: \"127.0.0.1\"}
      - {containerPort: 30090, hostPort: ${web_api_port}, listenAddress: \"127.0.0.1\"}
      - {containerPort: 30791, hostPort: ${mcp_port}, listenAddress: \"127.0.0.1\"}
      - {containerPort: 30330, hostPort: ${grafana_port}, listenAddress: \"127.0.0.1\"}"
  # kind cannot add a port to a running cluster.
  docker port "${nonprod}-control-plane" 30791 >/dev/null 2>&1 || fail "${nonprod} was created without the Control API's or the MCP server's port: run scripts/k8s-install.sh down, then up"
  docker port "${nonprod}-control-plane" 30330 >/dev/null 2>&1 || fail "${nonprod} was created without Grafana's port (30330): run scripts/k8s-install.sh down, then up"
  create_cluster "${prod}" ""

  say "model server (${ollama_url}, model ${engine_model}), asked from a pod of ${ctx_nonprod}"
  kubectl --context "${ctx_nonprod}" create namespace "${data_ns}" --dry-run=client -o yaml | kubectl --context "${ctx_nonprod}" apply -f - >/dev/null
  engine=true
  probe_models || engine=false
  if [ "${engine}" = true ]; then
    echo "reached: the engine is installed in ${ctx_nonprod}, and the gateway serves the goal agent"
    [ -n "${playground_agents}" ] || playground_agents='[{"id":"concierge","name":"Concierge"}]'
  else
    echo "NOT reached, or without ${engine_model}: the engine is not installed, and the gateway serves the mock agent"
    [ -n "${playground_agents}" ] || playground_agents='[{"id":"mock","name":"Mock agent"}]'
  fi

  if [ "${ui_on}" = true ]; then
  say "UI image"
  # The UI is built from what is committed in ui_source, so that no local node_modules or build output enters the image.
  ui_ctx="$(mktemp -d)"; git -C "${ui_source}" archive HEAD | tar -x -C "${ui_ctx}"
  # Named as the chart names it: the release publishes no UI image, and the chart renders one only with ui.enabled.
  ui_image="${registry}/robotelos-ui:${tag}"
  # ui/Dockerfile requires all three; the page's footer shows VERSION, the labels carry REVISION and CREATED.
  ui_revision="$(git -C "${ui_source}" rev-parse HEAD)"
  ui_created="$(date -u +%Y-%m-%dT%H:%M:%SZ)"
  docker build -q --provenance=false --sbom=false -f "${root}/ui/Dockerfile" --build-arg "VERSION=${tag}" --build-arg "REVISION=${ui_revision}" --build-arg "CREATED=${ui_created}" --build-arg "NEXT_PUBLIC_ROBOTELOS_PLAYGROUND_AGENTS=${playground_agents}" -t "${ui_image}" "${ui_ctx}" >/dev/null; rm -rf "${ui_ctx}"
  kind load docker-image "${owned_images[@]}" "${ui_image}" --name "${nonprod}" >/dev/null
  kind load docker-image "${owned_images[@]}" --name "${prod}" >/dev/null
  fi
  kubectl config use-context "${ctx_nonprod}" >/dev/null

  say "Grafana (${ctx_nonprod}, namespace ${obs_ns}; the first run pulls a large image)"
  create_grafana_secret "${ctx_nonprod}"
  pod_cidr="$(kubectl --context "${ctx_nonprod}" -n kube-system get configmap kubeadm-config -o jsonpath='{.data.ClusterConfiguration}' | awk '/podSubnet:/{print $2}')"
  [ -n "${pod_cidr}" ] || fail "${ctx_nonprod}: no pod network found in kubeadm-config"
  # Sign in with Keycloak. The redirect address of the realm's client is fixed (port 3330), so another port means no sign-in.
  # The secret is made and put into its Secret before the chart, so that Grafana's pod finds it; Keycloak's Service, with
  # the fixed ClusterIP the chart maps its name to (inside kind's service network), is created later with the control plane.
  sso=()
  sso_on=false
  if [ "${grafana_port}" = 3330 ]; then
    svc_cidr="$(kubectl --context "${ctx_nonprod}" -n kube-system get configmap kubeadm-config -o jsonpath='{.data.ClusterConfiguration}' | awk '/serviceSubnet:/{print $2}')"
    case "${svc_cidr}" in 10.96.*) ;; *) fail "${ctx_nonprod}: the service network is '${svc_cidr}', which does not hold Keycloak's fixed address 10.96.100.81";; esac
    sso_on=true
    sso_secret="$(credential grafana-sso)"
    sso_secret_before="$(grafana_sso_secret_in_cluster)"
    apply_grafana_sso_secret "${sso_secret}"
    sso=(--set sso.enabled=true)
  else
    echo "NOTICE: ROBOTELOS_GRAFANA_PORT=${grafana_port}: Grafana's sign-in with Keycloak stays off (its redirect address has port 3330); sign in with the password"
  fi
  helm upgrade --install robotelos-observability "${root}/deploy/helm/robotelos-observability-dev" --kube-context "${ctx_nonprod}" \
    --namespace "${obs_ns}" --wait --timeout 15m --set "podCIDR=${pod_cidr}" ${sso[@]+"${sso[@]}"}
  # Where the control plane and the gateway export to; metrics every 5 s, so that a person sees them soon.
  telemetry=(--set "telemetry.endpoint=http://robotelos-otlp.${obs_ns}.svc:4318" --set-string telemetry.metricExportInterval=5000)

  say "control plane (${ctx_nonprod}, namespace ${control_ns})"
  # The name of the node's container, not its address: Docker resolves it in the shared kind network, and it
  # stays the same when Docker restarts and hands out other addresses.
  endpoint_host="${nonprod}-control-plane"
  tok_nonprod="$(credential nonprod)"; tok_prod="$(credential prod)"
  # Continuous profiling, of the nonprod installation only: in each profiled pod an alloy sidecar sends the profiles to the
  # Pyroscope in the Grafana pod. The node pulls the sidecar's image, as it does Grafana's.
  profiling=(--set profiling.enabled=true --set "profiling.pyroscopeURL=http://robotelos-pyroscope.${obs_ns}.svc:4040")
  # The versioned installer may target a pinned chart that predates the ui.gatewayURL rename.
  # Each chart consumes only the key it defines; this is limited to this upgrade path.
  helm upgrade --install robotelos-control "${chart_control}" ${chart_version[@]+"${chart_version[@]}"} --kube-context "${ctx_nonprod}" \
    --namespace "${control_ns}" --create-namespace --wait --timeout 8m "${telemetry[@]}" "${profiling[@]}" \
    ${image_args[@]+"${image_args[@]}"} \
    --set "fleetEndpoint.hosts={${endpoint_host}}" \
    --set "mcp.publicURL=https://127.0.0.1:${mcp_port}" \
    --set "ui.protocolURL=http://robotelos-gateway.${data_ns}.svc:8787" \
    --set "ui.gatewayURL=http://robotelos-gateway.${data_ns}.svc:8787" --set ui.gatewayEnvironment=dev --set "ui.gatewayFleetID=${fleet_id_nonprod}" \
    --set "ui.origin=http://127.0.0.1:${ui_port}" --set "oidc.redirectURL=http://127.0.0.1:${ui_port}/auth/callback" \
    --set "fleets[0].name=nonprod" --set "fleets[0].class=nonprod" --set "fleets[0].credentialHash=$(hash_of "${tok_nonprod}")" --set "fleets[0].id=${fleet_id_nonprod}" \
    --set "fleets[1].name=prod" --set "fleets[1].class=prod" --set "fleets[1].credentialHash=$(hash_of "${tok_prod}")" --set "fleets[1].id=${fleet_id_prod}"
  if [ "${sso_on}" = true ]; then
    say "Grafana's sign-in with Keycloak (the secret of the client robotelos-grafana)"
    kubectl --context "${ctx_nonprod}" -n "${control_ns}" rollout status deploy/robotelos-keycloak --timeout=180s
    keycloak_ensure_grafana_secret "${sso_secret}" || fail "Keycloak (${keycloak_url}) did not take the secret of the client robotelos-grafana in 30 tries, or does not answer with it"
    pass "Keycloak holds the secret of the client robotelos-grafana"
    # Grafana reads the secret only when its pod starts: a pod of an earlier run with another secret needs a new start.
    if [ -n "${sso_secret_before}" ] && [ "${sso_secret_before}" != "${sso_secret}" ]; then
      kubectl --context "${ctx_nonprod}" -n "${obs_ns}" rollout restart deploy/robotelos-grafana >/dev/null
      kubectl --context "${ctx_nonprod}" -n "${obs_ns}" rollout status deploy/robotelos-grafana --timeout=180s
    fi
  fi
  kubectl --context "${ctx_nonprod}" -n "${control_ns}" get secret robotelos-fleet-tls -o jsonpath='{.data.ca\.crt}' | base64 -d >"${state}/ca.crt"
  kubectl --context "${ctx_nonprod}" -n "${control_ns}" get secret robotelos-api-tls -o jsonpath='{.data.ca\.crt}' | base64 -d >"${state}/api-ca.crt"

  kubectl --context "${ctx_nonprod}" -n "${control_ns}" get secret robotelos-mcp-tls -o jsonpath='{.data.ca\.crt}' | base64 -d >"${state}/mcp-ca.crt"

  say "data planes (namespace ${data_ns} in each cluster)"
  for pair in "${ctx_nonprod}:nonprod" "${ctx_prod}:prod"; do
    ctx="${pair%%:*}"; fleet="${pair##*:}"
    kubectl --context "${ctx}" create namespace "${data_ns}" --dry-run=client -o yaml | kubectl --context "${ctx}" apply -f - >/dev/null
    kubectl --context "${ctx}" -n "${data_ns}" create secret generic robotelos-fleet-ca --from-file=ca.crt="${state}/ca.crt" --dry-run=client -o yaml | kubectl --context "${ctx}" apply -f - >/dev/null
    kubectl --context "${ctx}" -n "${data_ns}" create secret generic robotelos-fleet-credential --from-file=credential="${state}/${fleet}.credential" --dry-run=client -o yaml | kubectl --context "${ctx}" apply -f - >/dev/null
    # Both fleets publish releases into a data database, which a canary needs.
    create_release_db_secret "${ctx}" "${fleet}"
    # The fleet agent writes the secret revocations of its snapshot as its own revoker login.
    release_store=(--set releaseStore.dev=true --set releaseStore.revoker=true)
    # Without a gateway the development database takes its owner's password from the release store's secret.
    [ "${fleet}" = nonprod ] || release_store+=(--set devDatabase.ownerSecret=robotelos-release-db)
    gateway=()
    # Chat: one UI, so one gateway, in the nonprod cluster, with its own development database.
    if [ "${fleet}" = nonprod ]; then
      create_conversation_db_secret "${ctx}"
      gateway=(--set gateway.enabled=true --set "gateway.jwksURL=http://robotelos-controlplane.${control_ns}.svc:8090/.well-known/jwks.json" \
        --set gateway.environment=dev --set "gateway.fleetID=${fleet_id_nonprod}" "${telemetry[@]}")
      # The gateway and the fleet agent of this cluster; the prod cluster is not profiled.
      gateway+=("${profiling[@]}")
      if [ "${engine}" = true ]; then
        gateway+=(--set engine.enabled=true --set "engine.models.ollamaURL=${ollama_url}" --set "engine.models.model=${engine_model}")
        # Released agents answer chat: the gateway reads the data database that the release store creates, as environment dev.
        gateway+=(--set gateway.releasedAgents.environment=dev)
      fi
    fi
    helm upgrade --install robotelos-data "${chart_data}" ${chart_version[@]+"${chart_version[@]}"} --kube-context "${ctx}" \
      --namespace "${data_ns}" --wait --timeout 8m ${image_args[@]+"${image_args[@]}"} \
      --set "controlPlane.address=${endpoint_host}:30443" --set "fleet=${fleet}" "${release_store[@]}" ${gateway[@]+"${gateway[@]}"}
  done
  # An image can change under the same tag between runs.
  kubectl --context "${ctx_nonprod}" -n "${control_ns}" rollout restart deploy/robotelos-controlplane deploy/robotelos-mcp ${ui_deploy} >/dev/null
  kubectl --context "${ctx_nonprod}" -n "${control_ns}" rollout status deploy/robotelos-controlplane --timeout=180s
  if [ "${ui_on}" = true ]; then
    kubectl --context "${ctx_nonprod}" -n "${control_ns}" rollout status deploy/robotelos-ui --timeout=120s
  fi
  kubectl --context "${ctx_nonprod}" -n "${control_ns}" rollout status deploy/robotelos-mcp --timeout=120s
  kubectl --context "${ctx_nonprod}" -n "${data_ns}" rollout restart deploy/robotelos-gateway >/dev/null
  kubectl --context "${ctx_nonprod}" -n "${data_ns}" rollout status deploy/robotelos-gateway --timeout=180s
  if [ "${engine}" = true ]; then
    kubectl --context "${ctx_nonprod}" -n "${data_ns}" rollout restart deploy/robotelos-engine >/dev/null
    kubectl --context "${ctx_nonprod}" -n "${data_ns}" rollout status deploy/robotelos-engine --timeout=180s
  fi
  # The agents' image can have changed too, and their init containers migrate the data database again.
  for ctx in "${ctx_nonprod}" "${ctx_prod}"; do
    kubectl --context "${ctx}" -n "${data_ns}" rollout restart deploy/robotelos-fleet-agent >/dev/null
    kubectl --context "${ctx}" -n "${data_ns}" rollout status deploy/robotelos-fleet-agent --timeout=180s
  done
  say "ready"
  if [ "${ui_on}" = true ]; then
    echo "UI:       http://127.0.0.1:${ui_port}   (sign in as admin@robotelos.ai, password RobotelosLocal-Admin1!; development users only)"
  else
    echo "UI:       none (the release publishes no UI image yet); the Control API is on 127.0.0.1:${api_port}, the MCP server on ${mcp_port}"
  fi
  echo "Grafana:  http://127.0.0.1:${grafana_port}   (user admin; the password is in ${state}/grafana-admin.credential)"
  if [ "${sso_on}" = true ]; then
    echo "          or the button Keycloak on its login page (admin@robotelos.ai becomes Grafana Admin, any other account Viewer); the secret is lost when Keycloak's pod restarts: run up again"
  fi
  profiled_engine=""
  [ "${engine}" != true ] || profiled_engine=", robotelos-engine"
  echo "Profiles: Grafana, Explore, data source Pyroscope, services robotelos-gateway, robotelos-controlplane, robotelos-fleet-agent${profiled_engine} (nonprod only)"
  echo "CLI:      robotelos context set kind --api 127.0.0.1:${api_port} --issuer http://keycloak.robotelos.localhost:${keycloak_port}/realms/robotelos --login --ca-file .k8s-install/api-ca.crt --web http://127.0.0.1:${web_api_port} --use"
  echo "MCP:      claude mcp add --transport http robotelos https://127.0.0.1:${mcp_port}/mcp   (start Claude Code with NODE_EXTRA_CA_CERTS=${state}/mcp-ca.crt, then /mcp to sign in)"
  echo "Next:     create a project after signing in (fleets are granted within a minute), then scripts/k8s-install.sh verify"
  ;;
verify)
  need kubectl; need helm; need curl
  say "charts"
  helm lint "${root}/deploy/helm/robotelos-control" >/dev/null && pass "robotelos-control lints"
  helm lint "${root}/deploy/helm/robotelos-observability-dev" --set podCIDR=10.244.0.0/16 >/dev/null && pass "robotelos-observability-dev lints"
  helm lint "${root}/deploy/helm/robotelos-data" --set controlPlane.address=x:1 --set releaseStore.dev=true >/dev/null && pass "robotelos-data lints"
  cmp -s "${root}/operator/config/crd/runtime.robotelos.io_agentruntimepools.yaml" "${root}/deploy/helm/robotelos-data/crds/runtime.robotelos.io_agentruntimepools.yaml" || fail "the chart's CRD differs from operator/config/crd"
  pass "the chart's CRD is the operator's CRD"

  say "separation of the namespaces"
  for ctx in "${ctx_nonprod}" "${ctx_prod}"; do
    names="$(kubectl --context "${ctx}" -n "${data_ns}" get deploy,sts,svc -o name | sort | tr '\n' ' ')"
    case "${names}" in *robotelos-postgres*|*robotelos-controlplane*|*robotelos-keycloak*|*robotelos-ui*|*robotelos-mcp*) fail "${ctx}: ${data_ns} holds a control plane workload: ${names}";; esac
    case "${names}" in *robotelos-conversation-db*) ;; *) fail "${ctx}: ${data_ns} has no development data database: ${names}";; esac
    pass "${ctx}: ${data_ns} holds only the data plane (${names})"
  done
  kubectl --context "${ctx_prod}" get ns "${control_ns}" >/dev/null 2>&1 && fail "${ctx_prod} has a ${control_ns} namespace"
  pass "the prod cluster has no control plane namespace"
  names="$(kubectl --context "${ctx_nonprod}" -n "${control_ns}" get deploy,sts -o name | tr '\n' ' ')"
  case "${names}" in *operator*|*fleet-agent*) fail "${control_ns} holds a data plane workload: ${names}";; esac
  pass "${control_ns} holds no operator and no fleet agent"
  kubectl --context "${ctx_nonprod}" -n "${control_ns}" get secret robotelos-fleet-credential >/dev/null 2>&1 && fail "the fleet credentials are in ${control_ns}"
  pass "no fleet credential is stored in ${control_ns} (only its hash is in the database)"

  say "everything is running"
  for ctx in "${ctx_nonprod}" "${ctx_prod}"; do
    kubectl --context "${ctx}" -n "${data_ns}" wait --for=condition=Available deploy --all --timeout=60s >/dev/null || fail "${ctx}: a data plane deployment is not available"
    pass "${ctx}: operator and fleet agent are available"
  done
  kubectl --context "${ctx_nonprod}" -n "${control_ns}" wait --for=condition=Available deploy --all --timeout=60s >/dev/null || fail "a control plane deployment is not available"
  if kubectl --context "${ctx_nonprod}" -n "${control_ns}" get deploy robotelos-ui >/dev/null 2>&1; then pass "control plane, UI and Keycloak are available"; else pass "control plane and Keycloak are available (no UI is installed)"; fi

  say "both fleets publish releases into a data database"
  for ctx in "${ctx_nonprod}" "${ctx_prod}"; do
    env="$(kubectl --context "${ctx}" -n "${data_ns}" get deploy robotelos-fleet-agent -o jsonpath='{.spec.template.spec.containers[0].env[*].name}')"
    case "${env}" in *ROBOTELOS_FLEET_RELEASE_DIR*) fail "${ctx}: the fleet agent activates releases in a directory";; *ROBOTELOS_FLEET_DATA_DATABASE_URL_FILE*) ;; *) fail "${ctx}: the fleet agent has no data database";; esac
    kubectl --context "${ctx}" -n "${data_ns}" rollout status sts/robotelos-conversation-db --timeout=60s >/dev/null || fail "${ctx}: the development database is not ready"
    ok="$(kubectl --context "${ctx}" -n "${data_ns}" exec robotelos-conversation-db-0 -- psql -X -At -U robotelos robotelos_data -c "SELECT NOT rolsuper AND NOT rolbypassrls AND pg_has_role(rolname, 'robotelos_release_writer', 'member') AND to_regclass('serving_releases') IS NOT NULL FROM pg_roles WHERE rolname = 'robotelos_release_writer_login'")"
    [ "${ok}" = t ] || fail "${ctx}: robotelos_data has no release store, or its writer login is missing, superuser or bypasses row level security"
    pass "${ctx}: the fleet agent publishes into robotelos_data as a login that row level security binds"
    case "${env}" in *ROBOTELOS_FLEET_REVOKER_DATABASE_URL_FILE*) ;; *) fail "${ctx}: the fleet agent has no revoker login robotelos_fleet_revoker (releaseStore.revoker is off)";; esac
    ok="$(kubectl --context "${ctx}" -n "${data_ns}" exec robotelos-conversation-db-0 -- psql -X -At -U robotelos robotelos_data -c "SELECT NOT rolsuper AND NOT rolbypassrls AND pg_has_role(rolname, 'robotelos_secret_revoker', 'member') AND NOT EXISTS (SELECT 1 FROM pg_auth_members m JOIN pg_roles r ON r.oid = m.roleid WHERE m.member = pg_roles.oid AND r.rolname <> 'robotelos_secret_revoker') AND to_regclass('fleet_secret_revocations') IS NOT NULL FROM pg_roles WHERE rolname = 'robotelos_fleet_revoker'")"
    [ "${ok}" = t ] || fail "${ctx}: the revoker login robotelos_fleet_revoker is missing, superuser, bypasses row level security, is a member of another role or robotelos_data has no fleet_secret_revocations"
    pass "${ctx}: the fleet agent writes secret revocations as its own login that row level security binds"
  done

  engine="$(engine_deployment)"
  if [ -n "${engine}" ]; then
    say "engine"
    kubectl --context "${ctx_nonprod}" -n "${data_ns}" rollout status deploy/robotelos-engine --timeout=120s >/dev/null || fail "the engine is not ready"
    ok="$(kubectl --context "${ctx_nonprod}" -n "${data_ns}" exec robotelos-conversation-db-0 -- psql -X -At -U robotelos robotelos_data -c "SELECT NOT rolsuper AND NOT rolbypassrls AND pg_has_role(rolname, 'robotelos_engine', 'member') FROM pg_roles WHERE rolname = 'svc_engine_role'")"
    [ "${ok}" = t ] || fail "the engine's login svc_engine_role is missing, is no member of robotelos_engine, is superuser or bypasses row level security"
    pass "the engine is ready, and its login is a member of robotelos_engine that is no superuser and does not bypass row level security"
  fi

  say "both fleets are connected to the control plane"
  for f in nonprod prod; do
    ok=""
    for _ in $(seq 1 30); do
      n="$(psql_owner -c "SELECT count(*) FROM fleet_observation_sessions s JOIN fleets f ON f.id = s.fleet_id WHERE f.name = '${f}'" 2>/dev/null || echo 0)"
      if [ "${n:-0}" -gt 0 ]; then ok=1; break; fi
      sleep 2
    done
    [ -n "${ok}" ] || { kubectl --context "$([ "${f}" = prod ] && echo "${ctx_prod}" || echo "${ctx_nonprod}")" -n "${data_ns}" logs deploy/robotelos-fleet-agent --tail=30 >&2; fail "fleet ${f} has not opened a session with the control plane"; }
    pass "fleet ${f} has an open session (the ${f} agent reached the control plane)"
  done

  say "network"
  out="$(kubectl --context "${ctx_nonprod}" -n "${data_ns}" run net-probe --rm -i --restart=Never --quiet --image=postgres:19.0-alpine --image-pull-policy=IfNotPresent --command -- sh -c "pg_isready -h robotelos-postgres.${control_ns}.svc -p 5432 -t 3 || echo blocked" 2>&1 || true)"
  case "${out}" in *"accepting connections"*) fail "a pod of ${data_ns} reaches the control plane's database";; esac
  pass "a pod in ${data_ns} cannot reach the database in ${control_ns}"
  gateway_probe() { # the app label of the probing pod, in the control plane namespace
    kubectl --context "${ctx_nonprod}" -n "${control_ns}" run gw-probe --rm -i --restart=Never --quiet --labels="app=$1" --image=postgres:19.0-alpine --image-pull-policy=IfNotPresent --command -- sh -c "sleep 3; wget -q -T 6 -O - http://robotelos-gateway.${data_ns}.svc:8787/healthz >/dev/null 2>&1 && echo reached || echo blocked" 2>&1 | tail -1 || true
  }
  case "$(gateway_probe robotelos-ui)" in reached) ;; *) fail "the UI cannot reach the gateway";; esac
  case "$(gateway_probe something-else)" in blocked) ;; *) fail "a pod that is not the UI reaches the gateway";; esac
  pass "only the UI reaches the gateway from outside ${data_ns}"
  say "Grafana"
  kubectl --context "${ctx_nonprod}" -n "${obs_ns}" wait --for=condition=Available deploy/robotelos-grafana --timeout=120s >/dev/null || fail "Grafana is not available"
  pass "Grafana is available"
  # Whether the sign-in is on is read from the Deployment, not from this shell's environment.
  if grafana_sso_enabled; then
    secret="$(grafana_sso_secret_in_cluster)"
    [ -n "${secret}" ] || fail "Grafana's sign-in with Keycloak is on, but ${obs_ns} has no secret ${grafana_sso_secret}: re-run scripts/k8s-install.sh up"
    case "$(keycloak_secret_verdict "${secret}")" in
      match) ;;
      mismatch) fail "Keycloak does not hold the secret of Grafana's client (a Keycloak that restarted has lost it): re-run scripts/k8s-install.sh up";;
      *) fail "Keycloak (${keycloak_url}) gave no usable answer for the client robotelos-grafana";;
    esac
    pass "the secret in ${grafana_sso_secret} is the one Keycloak holds for the client robotelos-grafana"
    # Grafana's login page is a single page application with no button in its HTML: its own address starts the sign-in.
    answer="$(curl -sS --max-time 20 -o /dev/null -w '%{http_code} %{redirect_url}' "http://127.0.0.1:${grafana_port}/login/generic_oauth" || true)"
    location="$(sed 's/%3A/:/g; s/%2F/\//g' <<<"${answer#* }")"
    [ "${answer%% *}" = 302 ] || fail "GET /login/generic_oauth on Grafana answered ${answer%% *}, not 302"
    case "${location}" in "${keycloak_issuer}/protocol/openid-connect/auth?"*) ;; *) fail "Grafana's sign-in redirects to '${location%%\?*}', not to Keycloak's auth endpoint";; esac
    case "${location}" in *"client_id=robotelos-grafana"*) ;; *) fail "Grafana's sign-in redirect has no client_id=robotelos-grafana";; esac
    case "${location}" in *"redirect_uri=http://127.0.0.1:3330/login/generic_oauth"*) ;; *) fail "Grafana's sign-in redirect has no redirect_uri=http://127.0.0.1:3330/login/generic_oauth";; esac
    pass "Grafana's /login/generic_oauth redirects to Keycloak's auth endpoint for the client robotelos-grafana"
  else
    echo "note: Grafana's sign-in with Keycloak is off (password login only)"
  fi
  # Addresses, not names: a probe that cannot resolve a name would count as blocked.
  grafana_ip="$(kubectl --context "${ctx_nonprod}" -n "${obs_ns}" get svc robotelos-grafana -o jsonpath='{.spec.clusterIP}')"
  otlp_ip="$(kubectl --context "${ctx_nonprod}" -n "${obs_ns}" get svc robotelos-otlp -o jsonpath='{.spec.clusterIP}')"
  node_ip="$(kubectl --context "${ctx_nonprod}" get nodes -o jsonpath='{.items[0].status.addresses[?(@.type=="InternalIP")].address}')"
  [ -n "${grafana_ip}" ] && [ -n "${otlp_ip}" ] && [ -n "${node_ip}" ] || fail "Grafana's addresses are unknown"
  port_probe() { # namespace, address, port
    kubectl --context "${ctx_nonprod}" -n "$1" run obs-probe --rm -i --restart=Never --quiet --labels="app=something-else" --image=postgres:19.0-alpine --image-pull-policy=IfNotPresent --command -- sh -c "sleep 3; nc -w 6 $2 $3 </dev/null >/dev/null 2>&1 && echo reached || echo blocked" 2>&1 | tail -1 || true
  }
  for ns in "${control_ns}" "${data_ns}"; do
    case "$(port_probe "${ns}" "${grafana_ip}" 3000)" in blocked) ;; *) fail "a pod of ${ns} reaches Grafana through its service";; esac
    case "$(port_probe "${ns}" "${node_ip}" 30330)" in blocked) ;; *) fail "a pod of ${ns} reaches Grafana through the node port";; esac
    pass "a pod of ${ns} cannot reach Grafana, neither through its service nor through the node port"
  done
  case "$(port_probe "${control_ns}" "${otlp_ip}" 4317)" in blocked) ;; *) fail "an unrelated pod reaches the telemetry receiver";; esac
  pass "an unrelated pod cannot send telemetry (4317)"
  say "profiling"
  # Whole seconds, in milliseconds: not every date has %N.
  since="$(date +%s)000"
  profiled_pod() { # namespace, app, the containers that must be Ready -> the pod's address
    local ns="$1" app="$2" want="$3" pod ready ip
    kubectl --context "${ctx_nonprod}" -n "${ns}" rollout status "deploy/${app}" --timeout=120s >/dev/null || fail "${app} is not rolled out"
    # The pod that is not on its way out.
    pod="$(kubectl --context "${ctx_nonprod}" -n "${ns}" get pods -l "app=${app}" -o jsonpath='{range .items[*]}{.metadata.name} {.metadata.deletionTimestamp}{"\n"}{end}' | awk 'NF==1{print $1; exit}')"
    [ -n "${pod}" ] || fail "there is no pod of ${app}"
    ready="$(kubectl --context "${ctx_nonprod}" -n "${ns}" get pod "${pod}" -o jsonpath='{range .status.containerStatuses[*]}{.name}={.ready} {end}')"
    [ "${ready}" = "${want}" ] || fail "the pod of ${app} is not Ready with its alloy sidecar: ${ready}"
    ip="$(kubectl --context "${ctx_nonprod}" -n "${ns}" get pod "${pod}" -o jsonpath='{.status.podIP}')"
    [ -n "${ip}" ] || fail "the address of the pod of ${app} is unknown"
    echo "${ip}"
  }
  gw_ip="$(profiled_pod "${data_ns}" robotelos-gateway "alloy=true gateway=true ")"
  cp_ip="$(profiled_pod "${control_ns}" robotelos-controlplane "alloy=true controlplane=true ")"
  agent_ip="$(profiled_pod "${data_ns}" robotelos-fleet-agent "agent=true alloy=true ")"
  pass "the gateway, control plane and fleet agent pods are Ready with their alloy sidecars"
  services=(robotelos-gateway robotelos-controlplane robotelos-fleet-agent)
  engine_ip=""
  if [ -n "${engine}" ]; then
    engine_ip="$(profiled_pod "${data_ns}" robotelos-engine "alloy=true engine=true ")"
    services+=(robotelos-engine)
    pass "the engine pod is Ready with its alloy sidecar"
  fi
  pyroscope_ip="$(kubectl --context "${ctx_nonprod}" -n "${obs_ns}" get svc robotelos-pyroscope -o jsonpath='{.spec.clusterIP}')"
  [ -n "${pyroscope_ip}" ] || fail "the address of Pyroscope is unknown"
  closed_ports() { # namespace of the probe, pod address, whose pod
    local port
    for port in 6060 12345; do
      case "$(port_probe "$1" "$2" "${port}")" in blocked) ;; *) fail "port ${port} of the $3 pod is reachable from another pod";; esac
    done
  }
  # From inside the namespace, which the network policy admits: only the loopback binding refuses these.
  case "$(port_probe "${data_ns}" "${gw_ip}" 8787)" in reached) ;; *) fail "the probe does not reach the gateway pod at all";; esac
  closed_ports "${data_ns}" "${gw_ip}" gateway
  pass "the gateway's pprof (6060) and alloy's server (12345) are not reachable from another pod, port 8787 is"
  case "$(port_probe "${control_ns}" "${cp_ip}" 8090)" in reached) ;; *) fail "the probe does not reach the control plane pod at all";; esac
  closed_ports "${control_ns}" "${cp_ip}" "control plane"
  pass "the control plane's pprof (6060) and alloy's server (12345) are not reachable from another pod, port 8090 is"
  closed_ports "${data_ns}" "${agent_ip}" "fleet agent"
  pass "the fleet agent's pprof (6060) and alloy's server (12345) are not reachable from another pod (limit: the agent listens on no port, so no port of its own pod shows that the probe reaches it; port 8787 of the gateway pod above shows only that the probe pod reaches pods of ${data_ns})"
  if [ -n "${engine}" ]; then
    case "$(port_probe "${data_ns}" "${engine_ip}" 8790)" in reached) ;; *) fail "the probe does not reach the engine pod at all";; esac
    closed_ports "${data_ns}" "${engine_ip}" engine
    pass "the engine's pprof (6060) and alloy's server (12345) are not reachable from another pod, port 8790 is"
  fi
  # The positive control of the probe below: the profiles do arrive. Asked through Grafana's Pyroscope data
  # source; the password goes to curl on stdin, so that no process list shows it.
  [ -s "${state}/grafana-admin.credential" ] || fail "there is no ${state}/grafana-admin.credential"
  deadline=$((SECONDS + 90))
  for service in "${services[@]}"; do
    arrived=""
    while :; do
      query='{"profileTypeID":"goroutine:goroutine:count:goroutine:count","labelSelector":"{service_name=\"'"${service}"'\"}","start":'"${since},\"end\":$(date +%s)000}"
      answer="$(printf 'user = "admin:%s"\n' "$(cat "${state}/grafana-admin.credential")" | curl -K - -sS --max-time 20 \
        -H 'Content-Type: application/json' --data "${query}" -w ' HTTP %{http_code}' \
        "http://127.0.0.1:${grafana_port}/api/datasources/proxy/uid/pyroscope/querier.v1.QuerierService/SelectMergeStacktraces" 2>&1 || true)"
      # Pyroscope writes 64 bit integers as strings and leaves out zeros.
      if grep -Eq '"total":"[1-9][0-9]*"' <<<"${answer}"; then arrived=1; break; fi
      [ "${SECONDS}" -lt "${deadline}" ] || break
      sleep 3
    done
    [ -n "${arrived}" ] || fail "Pyroscope has no goroutine profile of ${service} since this check began, after 90 s (last answer: $(tail -c 200 <<<"${answer}"))"
    pass "the profiles of ${service} arrive in Pyroscope (a goroutine profile taken since this check began)"
  done
  for ns in "${data_ns}" "${control_ns}"; do
    case "$(port_probe "${ns}" "${pyroscope_ip}" 4040)" in blocked) ;; *) fail "a pod of ${ns} that sends no profiles reaches Pyroscope";; esac
  done
  pass "a pod that is not a profile sender cannot reach Pyroscope (4040)"
  say "all checks passed"
  ;;
grant)
  need kubectl
  psql_owner -c "INSERT INTO fleet_account_grants (fleet_id, account_id) SELECT f.id, a.id FROM fleets f CROSS JOIN accounts a ON CONFLICT DO NOTHING" >/dev/null
  echo "accounts with a fleet grant: $(psql_owner -c 'SELECT count(DISTINCT account_id) FROM fleet_account_grants')"
  ;;
status)
  for ctx in "${ctx_nonprod}" "${ctx_prod}"; do echo "--- ${ctx}"; kubectl --context "${ctx}" get pods -A | grep -E 'robotelos-(control|data|observability)|NAMESPACE'; done
  echo "nonprod containers (alloy: continuous profiling):"
  pairs=("${data_ns}:robotelos-gateway" "${control_ns}:robotelos-controlplane" "${data_ns}:robotelos-fleet-agent")
  engine="$(engine_deployment)"
  [ -z "${engine}" ] || pairs+=("${data_ns}:robotelos-engine")
  for pair in "${pairs[@]}"; do
    echo "  ${pair##*:}: $(kubectl --context "${ctx_nonprod}" -n "${pair%%:*}" get deploy "${pair##*:}" -o jsonpath='{.spec.template.spec.containers[*].name}')"
  done
  ;;
revoke-check)
  revoke_check
  ;;
down)
  need kind
  kind delete cluster --name "${nonprod}"; kind delete cluster --name "${prod}"; rm -rf "${state}"
  ;;
*)
  echo "usage: $0 up|verify|grant|status|revoke-check|down" >&2; exit 2
  ;;
esac
