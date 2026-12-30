#!/usr/bin/env bash
# SPDX-FileCopyrightText: 2026 Robotelos contributors
# SPDX-License-Identifier: Apache-2.0
#
# Tests scripts/k8s-install.sh revoke-check and the revoker part of verify without a cluster: kubectl, curl, buf and the
# robotelos CLI are stubs on PATH that answer as the kind installation would. The stubs never write a token or a
# password; they log what was asked, and the test checks that no marker token or marker password appears in the
# script's output or in any file the run leaves behind. Needs bash only.
set -uo pipefail
here="$(cd "$(dirname "$0")" && pwd)"
script="${here}/k8s-install.sh"
fail=0
pass() { echo "ok   $1"; }
bad() { echo "FAIL $1"; fail=1; }

tmp="$(mktemp -d)"
trap 'rm -rf "${tmp}"' EXIT

# The markers: if one shows up in output or a file, a secret leaked.
ALEX_TOKEN=MARKER-TOKEN-alex-7f3a
SAM_TOKEN=MARKER-TOKEN-sam-91c2
ADMIN_TOKEN=MARKER-TOKEN-admin-55d0
GRANT_TOKEN=MARKER-GRANT-e4b1
INVITE_TOKEN=MARKER-INVITE-3b7f2d9a0c14
ALEX_PW=MARKER-PW-alex-0a9e
SAM_PW=MARKER-PW-sam-6c1d
TEAM_ACCT=dddddddd-dddd-4ddd-8ddd-dddddddddddd
# The server's texts (see the comments in k8s-install.sh revoke_check, derived from core.go, platformapi.go and
# secrets.go); the stub CLI prints them as the real one does: "robotelos: " CODE ": " message on stderr.
TEXT_NOT_MEMBER="PermissionDenied: forbidden: the caller is not a member of this account"
TEXT_NOT_FOUND="NotFound: not found: no version of this secret has this id"
TEXT_REPORTER="PermissionDenied: forbidden: the caller's role (reporter) does not hold the permission models.manage"
MODEL_ID=11111111-1111-4111-8111-111111111111
FLEET_ID=22222222-2222-4222-8222-222222222222
VERSION_ID=44444444-4444-4444-8444-444444444444
ALEX_ACCT=aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa
SAM_ACCT=bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbbb
CLI_UUID=cccccccc-cccc-4ccc-8ccc-cccccccccccc

write_stubs() { # dir
  local bin="$1/bin"
  mkdir -p "${bin}"
  # curl: Keycloak's token and admin endpoints. The config arrives on stdin (-K -).
  cat >"${bin}/curl" <<'EOF'
#!/usr/bin/env bash
cfg=""
for a in "$@"; do [ "$a" = "-K" ] && cfg="$(cat)"; done
url="$(sed -n 's/^url = "\(.*\)"$/\1/p' <<<"${cfg}")"
[ -n "${url}" ] || url="${!#}"
method="$(sed -n 's/^request = "\(.*\)"$/\1/p' <<<"${cfg}")"
want_code=""; for a in "$@"; do [ "$a" = "-w" ] && want_code=1; done
log() { echo "$*" >>"${STUB}/calls.log"; }
log "argv curl: $*"
case "${url}" in
  */realms/master/protocol/openid-connect/token)
    log "keycloak admin-token"; printf '{"access_token":"%s","expires_in":60}' "${STUB_ADMIN_TOKEN}";;
  */realms/robotelos/protocol/openid-connect/token)
    user="$(sed -n 's/^data-urlencode = "username=\(.*\)@example.test"$/\1/p' <<<"${cfg}")"
    grep -q '^data-urlencode = "grant_type=password"$' <<<"${cfg}" || { log "token without password grant"; exit 0; }
    grep -q '^data-urlencode = "client_id=robotelos-cli"$' <<<"${cfg}" || { log "token for another client"; exit 0; }
    grep -q '^data-urlencode = "password=..*"$' <<<"${cfg}" || { log "token without password"; exit 0; }
    log "token ${user}"
    # Hangs a moment so that the test can signal the script while it waits for this token.
    if [ "${STUB_HANG_TOKEN:-}" = "${user}" ]; then touch "${STUB}/hanging"; for _ in $(seq 1 15); do sleep 0.2; done; fi
    if [ "$(cat "${STUB}/direct")" != true ]; then printf '{"error":"unauthorized_client"}'; exit 0; fi
    if [ "${STUB_TOKEN_FAIL:-}" = "${user}" ]; then printf '{"error":"invalid_grant"}'; exit 0; fi
    case "${user}" in alex) t="${STUB_ALEX_TOKEN}";; sam) t="${STUB_SAM_TOKEN}";; *) exit 0;; esac
    printf '{"access_token":"%s","token_type":"Bearer"}' "${t}";;
  */admin/realms/robotelos/clients\?clientId=robotelos-cli)
    grep -q "Authorization: Bearer ${STUB_ADMIN_TOKEN}" <<<"${cfg}" || exit 0
    log "keycloak find-client"; printf '[{"id":"%s","clientId":"robotelos-cli","directAccessGrantsEnabled":%s}]' "${STUB_CLI_UUID}" "$(cat "${STUB}/direct")";;
  */admin/realms/robotelos/clients/*)
    grep -q "Authorization: Bearer ${STUB_ADMIN_TOKEN}" <<<"${cfg}" || { [ -n "${want_code}" ] && printf 401; exit 0; }
    if [ "${method}" = PUT ]; then
      if grep -q '"directAccessGrantsEnabled\\":true' <<<"${cfg}"; then log "keycloak enable"; echo true >"${STUB}/direct"
      elif grep -q '"directAccessGrantsEnabled\\":false' <<<"${cfg}"; then log "keycloak disable"
        # A second signal while Keycloak is being restored: the script must ignore it and finish the restore.
        if [ -n "${STUB_SECOND_SIGNAL:-}" ] && [ -s "${STUB}/pid" ] && [ ! -e "${STUB}/second" ]; then
          touch "${STUB}/second"; kill -"${STUB_SECOND_SIGNAL}" "$(cat "${STUB}/pid")" 2>/dev/null && log "second signal sent"; sleep 0.5
        fi
        [ -n "${STUB_RESTORE_FAIL:-}" ] || echo false >"${STUB}/direct"
      fi
      [ -n "${want_code}" ] && printf 204
    else
      log "keycloak read-client"; printf '{"id":"%s","clientId":"robotelos-cli","directAccessGrantsEnabled":%s}' "${STUB_CLI_UUID}" "$(cat "${STUB}/direct")"
    fi;;
  *) log "curl unexpected"; exit 7;;
esac
EOF
  # buf curl: the native Control API. Headers, a blank line and the body arrive on stdin.
  cat >"${bin}/buf" <<'EOF'
#!/usr/bin/env bash
in="$(cat)"
log() { echo "$*" >>"${STUB}/calls.log"; }
log "argv buf: $*"
case "$(sed -n 's/^Authorization: Bearer \(.*\)$/\1/p' <<<"${in}")" in
  "${STUB_ALEX_TOKEN}") user=alex; acct="${STUB_ALEX_ACCT}";;
  "${STUB_SAM_TOKEN}") user=sam; acct="${STUB_SAM_ACCT}";;
  *) echo "unauthenticated" >&2; exit 1;;
esac
case "${!#}" in
  */robotelos.controlplane.v1.Accounts/GetCurrentUser)
    log "buf current-user ${user}"; printf '{\n  "id":  "u-%s",\n  "activeAccountId":  "%s"\n}\n' "${user}" "${acct}";;
  */robotelos.controlplane.v1.Secrets/IssueSecretIntakeGrant)
    log "buf grant ${user}"
    [ -z "${STUB_GRANT_FAIL:-}" ] || { echo "rpc error: failed precondition" >&2; exit 1; }
    grep -q "\"secretRef\": *\"secret://models/${STUB_MODEL_ID}\"" <<<"${in}" || { echo "wrong secretRef" >&2; exit 1; }
    grep -q "\"fleetId\": *\"${STUB_FLEET_ID}\"" <<<"${in}" || { echo "wrong fleet" >&2; exit 1; }
    [ "${user}" = alex ] || { echo "rpc error: permission denied" >&2; exit 1; }
    grep -q "\"accountId\": *\"${STUB_TEAM_ACCT}\"" <<<"${in}" || { echo "wrong account" >&2; exit 1; }
    grep -q '"environment": *"dev"' <<<"${in}" || { echo "wrong environment" >&2; exit 1; }
    printf '{\n  "token":  "%s",\n  "versionId":  "%s",\n  "environment":  "dev"\n}\n' "${STUB_GRANT_TOKEN}" "${STUB_VERSION_ID}";;
  */robotelos.controlplane.v1.Accounts/AcceptInvitation)
    log "buf accept ${user}"
    [ -e "${STUB}/invited" ] && [ "${user}" = sam ] || { echo "not found" >&2; exit 1; }
    grep -q "\"token\": *\"${STUB_INVITE_TOKEN}\"" <<<"${in}" || { echo "not found" >&2; exit 1; }
    touch "${STUB}/member"
    printf '{\n  "id":  "%s",\n  "name":  "team",\n  "accountRole":  "reporter"\n}\n' "${STUB_TEAM_ACCT}";;
  *) log "buf unexpected"; exit 1;;
esac
EOF
  # The robotelos CLI: the token must come from the variable the context names, never from an argument.
  cat >"${bin}/robotelos" <<'EOF'
#!/usr/bin/env bash
log() { echo "$*" >>"${STUB}/calls.log"; }
log "argv cli: $*"
for a in "$@"; do case "$a" in *MARKER*) log "cli token in argv"; exit 9;; esac; done
[ -n "${ROBOTELOS_CONFIG:-}" ] || { log "cli without ROBOTELOS_CONFIG"; exit 9; }
if [ "$1 $2" = "context set" ]; then
  case " $* " in *" --token-env ROBOTELOS_REVOKE_CHECK_TOKEN "*) ;; *) log "cli context without token-env"; exit 9;; esac
  log "cli context-set"; echo "context" >"${ROBOTELOS_CONFIG}"; exit 0
fi
case "${ROBOTELOS_REVOKE_CHECK_TOKEN:-}" in
  "${STUB_ALEX_TOKEN}") user=alex;; "${STUB_SAM_TOKEN}") user=sam;;
  *) echo "Error: rpc error: code = Unauthenticated" >&2; exit 1;;
esac
# --account and -o are taken out; the account is the flag or the user's personal account.
pos=(); acct=""; prev=""; role=""; email=""
for a in "$@"; do
  case "${prev}" in --account) acct="$a"; prev=""; continue;; --role) role="$a"; prev=""; continue;; --email) email="$a"; prev=""; continue;; -o) prev=""; continue;; esac
  case "$a" in --account|-o|--email|--role) prev="$a";; *) pos+=("$a");; esac
done
set -- "${pos[@]}"
case "${acct}" in
  "") [ "${user}" = alex ] && where=alex || where=sam;;
  "${STUB_TEAM_ACCT}") where=team;; "${STUB_SAM_ACCT}") where=sam;; "${STUB_ALEX_ACCT}") where=alex;; *) where=other;;
esac
# The texts of the real CLI on stderr (robotelos: CODE: message); STUB_SAM_TEXT=generic replaces them with a vaguer one.
# STUB_REFUSE_BUT_WRITE=<account>-<kind>: refused, but one row of that kind appears in that account anyway.
deny() {
  [ -z "${STUB_REFUSE_BUT_WRITE:-}" ] || touch "${STUB}/wrote-${STUB_REFUSE_BUT_WRITE}"
  if [ "${STUB_SAM_TEXT:-}" = generic ]; then echo "robotelos: PermissionDenied: forbidden" >&2; else echo "robotelos: $1" >&2; fi; exit 1
}
case "$1 $2" in
  "account create") log "cli account-create ${user}"; touch "${STUB}/team"
    printf '{\n  "id":  "%s",\n  "name":  "%s",\n  "slug":  "x",\n  "isPersonalAccount":  false,\n  "accountRole":  "owner"\n}\n' "${STUB_TEAM_ACCT}" "$3";;
  "account invite") log "cli invite ${user} ${role}"
    [ "${user}" = alex ] && [ "$3" = "${STUB_TEAM_ACCT}" ] && [ "${email}" = sam@example.test ] || exit 1
    touch "${STUB}/invited"
    printf '{\n  "invitation":  {\n    "id":  "i-1",\n    "email":  "sam@example.test",\n    "accountRole":  "reporter",\n    "token":  "%s"\n  }\n}\n' "${STUB_INVITE_TOKEN}";;
  "apply -f") log "cli apply ${user} ${where}"; [ "${where}" = team ] || exit 1; grep -q '^kind: Model$' "$3" || exit 1; echo "model/x created version 1";;
  "get model") log "cli get-model ${user} ${where}"; [ "${where}" = team ] || exit 1; printf '{\n  "id":  "%s",\n  "name":  "%s"\n}\n' "${STUB_MODEL_ID}" "$3";;
  "get fleets") log "cli get-fleets ${user} ${where}"; [ "${where}" = team ] || exit 1
    printf '{\n  "fleets":  [\n    {\n      "id":  "33333333-3333-4333-8333-333333333333",\n      "name":  "prod"\n    },\n    {\n      "id":  "%s",\n      "name":  "nonprod",\n      "fleetClass":  "nonprod"\n    }\n  ]\n}\n' "${STUB_FLEET_ID}";;
  "revoke secret") log "cli revoke ${user} ${where}"
    [ "$3 $4" = "${STUB_MODEL_ID} ${STUB_VERSION_ID}" ] || exit 1
    if [ "${user}" = sam ]; then
      # STUB_SAM_ALLOWED=nonmember|own|reporter: the server would let sam revoke in that case.
      if [ "${where}" = sam ]; then
        [ "${STUB_SAM_ALLOWED:-}" = own ] || deny "NotFound: not found: no version of this secret has this id"
      elif [ ! -e "${STUB}/member" ]; then
        [ "${STUB_SAM_ALLOWED:-}" = nonmember ] || deny "PermissionDenied: forbidden: the caller is not a member of this account"
      else
        [ "${STUB_SAM_ALLOWED:-}" = reporter ] || deny "PermissionDenied: forbidden: the caller's role (reporter) does not hold the permission models.manage"
      fi
    elif [ "${where}" != team ]; then exit 1; fi
    touch "${STUB}/revoked"; echo "secret/$3 version $4 (dev): PENDING";;
  "get secret") log "cli get-secret ${user} ${where}"; [ "${where}" = team ] || exit 1
    # STUB_GET_SECRET_ERROR: the CLI fails, and its error text carries the caller's token (the script must not print it).
    if [ -n "${STUB_GET_SECRET_ERROR:-}" ]; then echo "robotelos: Unauthenticated: the token has expired (${ROBOTELOS_REVOKE_CHECK_TOKEN})" >&2; exit 1; fi
    state=GRANTED; [ -e "${STUB}/revoked" ] && state=PENDING
    if [ -e "${STUB}/revoked" ] && [ -z "${STUB_NEVER_REVOKED:-}" ]; then state=REVOKED; fi
    printf 'VERSION  ENVIRONMENT  STATE\n%s  dev  %s\n' "${STUB_VERSION_ID}" "${state}";;
  *) log "cli unexpected $1 $2"; exit 1;;
esac
EOF
  # kubectl: psql in the control plane's and the fleet's database (counts), and what verify reads.
  cat >"${bin}/kubectl" <<'EOF'
#!/usr/bin/env bash
log() { echo "$*" >>"${STUB}/calls.log"; }
log "argv kubectl: $*"
args=" $* "
sql=""; prev=""; for a in "$@"; do [ "${prev}" = "-c" ] && sql="$a"; prev="$a"; done
n=0; [ -e "${STUB}/revoked" ] && n=1
# The account a count asks about, and 1 when a refused call wrote a row of that kind there (STUB_REFUSE_BUT_WRITE).
acct=other; case "${sql}" in *"'${STUB_TEAM_ACCT}'"*) acct=team;; *"'${STUB_SAM_ACCT}'"*) acct=sam;; esac
w() { [ -e "${STUB}/wrote-${acct}-$1" ] && echo 1 || echo 0; }
case "${args}" in
  *" exec "*psql*)
    case "${sql}" in
      *robotelos_fleet_revoker*) log "verify revoker-login"; printf '%s\n' "${STUB_REVOKER_OK-t}";;
      *robotelos_release_writer_login*) printf 't\n';;
      *fleet_secret_revocations*) log "psql fleet-count${args%% -n *}"; echo "${n}";;
      *"INSERT INTO fleet_account_grants"*)
        # Which accounts the grant names: all of them (a JOIN or a read of accounts) or only the team account.
        case "${sql}" in
          *JOIN*|*"FROM accounts"*|*"accounts a"*) log "psql fleet-grant all-accounts";;
          *"'${STUB_TEAM_ACCT}'"*) log "psql fleet-grant team";;
          *) log "psql fleet-grant other";;
        esac;;
      *secret_version_states*) log "psql states"; echo "${n}";;
      # Each count has a value of its own (per table and account), so a comparison against the wrong baseline fails.
      *secret_revocations*) log "psql revocations ${acct}"
        case "${acct}" in team) echo $((n + $(w revocations)));; sam) echo $((7 + $(w revocations)));; *) echo 99;; esac;;
      *audit_events*) log "psql audit ${acct}"
        case "${acct}" in team) echo $((3 + n + $(w audit)));; sam) echo $((11 + $(w audit)));; *) echo 99;; esac;;
      *outbox_events*) log "psql outbox ${acct}"
        case "${acct}" in team) echo $((5 + n + $(w outbox)));; sam) echo $((13 + $(w outbox)));; *) echo 99;; esac;;
      *) log "psql unexpected"; exit 1;;
    esac;;
  *" get deploy,sts,svc -o name "*) printf 'deployment.apps/robotelos-fleet-agent\nstatefulset.apps/robotelos-conversation-db\n';;
  *" get deploy,sts -o name "*) printf 'deployment.apps/robotelos-controlplane\n';;
  *" get ns "*|*" get secret robotelos-fleet-credential "*) exit 1;;
  *" get deploy robotelos-fleet-agent "*) printf 'ROBOTELOS_FLEET_DATA_DATABASE_URL_FILE %s\n' "${STUB_REVOKER_ENV-ROBOTELOS_FLEET_REVOKER_DATABASE_URL_FILE}";;
  *" wait "*|*" rollout status "*|*" get deploy robotelos-ui "*) exit 0;;
  *) log "kubectl unexpected"; exit 1;;
esac
EOF
  printf '#!/usr/bin/env bash\nexit 0\n' >"${bin}/helm"
  chmod +x "${bin}"/*
  echo false >"$1/direct"
  : >"$1/calls.log"
}

# The environment of a run: the stubs first on PATH, the markers, the ids.
run_env() { # dir, extra VAR=value...
  local dir="$1"; shift
  mkdir -p "${dir}/state" "${dir}/home"
  echo "test CA" >"${dir}/state/api-ca.crt"
  env_args=(PATH="${dir}/bin:${PATH}" HOME="${dir}/home" STUB="${dir}" ROBOTELOS_K8S_INSTALL_STATE="${dir}/state" \
    STUB_ALEX_TOKEN="${ALEX_TOKEN}" STUB_SAM_TOKEN="${SAM_TOKEN}" STUB_ADMIN_TOKEN="${ADMIN_TOKEN}" STUB_GRANT_TOKEN="${GRANT_TOKEN}" \
    STUB_INVITE_TOKEN="${INVITE_TOKEN}" STUB_TEAM_ACCT="${TEAM_ACCT}" \
    STUB_MODEL_ID="${MODEL_ID}" STUB_FLEET_ID="${FLEET_ID}" STUB_VERSION_ID="${VERSION_ID}" STUB_ALEX_ACCT="${ALEX_ACCT}" \
    STUB_SAM_ACCT="${SAM_ACCT}" STUB_CLI_UUID="${CLI_UUID}" ROBOTELOS_REVOKE_ALEX_PASSWORD="${ALEX_PW}" \
    ROBOTELOS_REVOKE_SAM_PASSWORD="${SAM_PW}" ROBOTELOS_REVOKE_POLL_INTERVAL=1 TMPDIR="${dir}/tmp" "$@")
}
# run DIR [VAR=value ...] -- subcommand: runs the script with the stubs; output in DIR/out, exit code in DIR/code.
run() {
  local dir="$1"; shift
  local -a extra=()
  while [ "$1" != -- ]; do extra+=("$1"); shift; done; shift
  run_env "${dir}" ${extra[@]+"${extra[@]}"}
  env "${env_args[@]}" bash "${script}" "$@" >"${dir}/out" 2>&1
  echo $? >"${dir}/code"
}
new_case() { local d="${tmp}/$1"; mkdir -p "${d}/tmp"; write_stubs "${d}"; echo "${d}"; }
code_of() { cat "$1/code"; }
has_out() { grep -qF -- "$2" "$1/out"; }
# No marker appears in the output or in any file of the run (the stubs themselves are excluded: they hold none).
no_leak() { # dir, name
  local m hit=""
  for m in "${ALEX_TOKEN}" "${SAM_TOKEN}" "${ADMIN_TOKEN}" "${GRANT_TOKEN}" "${INVITE_TOKEN}" "${ALEX_PW}" "${SAM_PW}"; do
    if grep -rqF --exclude-dir=bin -- "${m}" "$1"; then hit="${hit} ${m}"; fi
  done
  [ -z "${hit}" ] && pass "$2: no token or password marker in output or files" || bad "$2: markers leaked:${hit}"
}
# The invitation token and the passwords are in neither stdout/stderr nor the argv of any stub call (calls.log has
# every stub's argv); the CLI also never sees a marker as an argument.
no_secret_in_argv() { # dir, name
  local m hit=""
  for m in "${INVITE_TOKEN}" "${ALEX_PW}" "${SAM_PW}"; do
    if grep -qF -- "${m}" "$1/out" || grep -qF -- "${m}" "$1/calls.log"; then hit="${hit} ${m}"; fi
  done
  grep -q "^cli token in argv$" "$1/calls.log" && hit="${hit} (a marker in the CLI's argv)"
  grep -q "^argv " "$1/calls.log" || hit="${hit} (no argv logged at all)"
  [ -z "${hit}" ] && pass "$2: no invitation token or password in stdout/stderr or in any argv" || bad "$2: in stdout/stderr or argv:${hit}"
}
restored() { # dir, name
  [ "$(cat "$1/direct")" = false ] && pass "$2: robotelos-cli has password grants off again" || bad "$2: robotelos-cli still allows password grants"
}
# in_order DIR LINE...: each line occurs in calls.log, after the one before it.
in_order() {
  local dir="$1" at=0 line n; shift
  for line in "$@"; do
    n="$(awk -v want="${line}" -v after="${at}" 'NR > after && $0 == want {print NR; exit}' "${dir}/calls.log")"
    [ -n "${n}" ] || { echo "    missing after line ${at}: ${line}"; return 1; }
    at="${n}"
  done
}

# The script itself never traces commands.
if grep -nE '^[^#]*set -[a-wyz]*x|^[^#]*set -o xtrace' "${script}"; then bad "k8s-install.sh turns on command tracing"; else pass "k8s-install.sh never turns on command tracing"; fi

# The UI image gets the three build arguments ui/Dockerfile requires (issue #660); the revision is the one of the source
# the image is built from. Static: building the image needs Docker and kind.
ui_build="$(grep -E '^[^#]*docker build .*ui/Dockerfile' "${script}")"
missing=""
for a in 'VERSION=${tag}' 'REVISION=${ui_revision}' 'CREATED=${ui_created}'; do
  grep -qF -- "--build-arg \"${a}\"" <<<"${ui_build}" || missing="${missing} ${a}"
done
grep -qE '^[^#]*ui_revision="\$\(git -C "\$\{ui_source\}" rev-parse HEAD\)"' "${script}" || missing="${missing} ui_revision-from-ui_source"
grep -qE '^[^#]*ui_created="\$\(date -u \+%Y-%m-%dT%H:%M:%SZ\)"' "${script}" || missing="${missing} ui_created"
[ -z "${missing}" ] && pass "the UI image is built with VERSION, REVISION (of ui_source) and CREATED" \
  || bad "the UI image build lacks:${missing}"

# 1. The run that works.
d="$(new_case ok)"; run "${d}" -- revoke-check
[ "$(code_of "${d}")" = 0 ] && pass "revoke-check passes against a working installation" || { bad "revoke-check failed: $(cat "${d}/out")"; }
has_out "${d}" "PASS" && pass "revoke-check prints PASS" || bad "revoke-check printed no PASS"
has_out "${d}" "NOT provable" && pass "revoke-check names what it does not prove" || bad "revoke-check does not name what it cannot prove"
has_out "${d}" "against stubs only" && pass "revoke-check says it is verified against stubs only until the live run" || bad "revoke-check does not say it is verified against stubs only"
has_out "${d}" "is not a member of the account (PermissionDenied)" && has_out "${d}" "lacks models.manage (PermissionDenied)" \
  && pass "the PASS summary says what the negative cases prove" || bad "the PASS summary does not name the negative cases: $(tail -12 "${d}/out")"
for t in "${TEXT_NOT_MEMBER}" "${TEXT_NOT_FOUND}" "${TEXT_REPORTER}"; do
  has_out "${d}" "refused with '${t}'" && pass "sam is refused with exactly: ${t}" || bad "no refusal with: ${t}"
done
if in_order "${d}" "keycloak find-client" "keycloak enable" "token alex" "token sam" "keycloak disable" "cli context-set" \
  "buf current-user alex" "buf current-user sam" "cli account-create alex" "psql fleet-grant team" "cli apply alex team" \
  "cli get-model alex team" "cli get-fleets alex team" "buf grant alex" \
  "psql audit team" "psql outbox team" "psql revocations sam" "psql audit sam" "psql outbox sam" \
  "cli revoke sam team" "psql revocations team" "psql audit team" "psql outbox team" "psql revocations sam" "psql audit sam" "psql outbox sam" \
  "cli revoke sam sam" "psql revocations team" "psql audit team" "psql outbox team" "psql revocations sam" "psql audit sam" "psql outbox sam" \
  "cli invite alex reporter" "buf accept sam" \
  "cli revoke sam team" "psql revocations team" "psql audit team" "psql outbox team" "psql revocations sam" "psql audit sam" "psql outbox sam" \
  "cli revoke alex team" "cli get-secret alex team" "psql revocations team" "psql audit team" "psql outbox team" "psql states"; then
  pass "revoke-check calls in the order: Keycloak on, tokens, Keycloak off, team account, fleet grant, model, grant, sam as non-member, sam in his account, invite, accept, sam as reporter, revoke, poll, counts"
else bad "revoke-check call order: $(grep -v '^argv ' "${d}/calls.log" | tr '\n' '|')"; fi
grep -q "^psql fleet-grant all-accounts$" "${d}/calls.log" && bad "the fleet grant names every account, not only the team: $(grep '^argv kubectl: .*fleet_account_grants' "${d}/calls.log")" \
  || pass "the fleet grant names only the team account"
grep -q "^argv kubectl: .*INSERT INTO fleet_account_grants .*'${TEAM_ACCT}'" "${d}/calls.log" && grep -q "^psql fleet-grant team$" "${d}/calls.log" \
  && pass "the fleet grant's statement holds the team account id" || bad "the fleet grant's statement does not hold the team id ${TEAM_ACCT}"
grep -q "^psql fleet-count --context kind-robotelos-install-nonprod" "${d}/calls.log" && pass "the fleet's count is read in the nonprod cluster's data database" || bad "no fleet count in the nonprod cluster: $(tr '\n' '|' <"${d}/calls.log")"
grep -q "^argv buf: .*Accounts/AcceptInvitation" "${d}/calls.log" && pass "the invitation is accepted through the native API (token in the body on stdin)" || bad "no AcceptInvitation call"
restored "${d}" ok; no_leak "${d}" ok; no_secret_in_argv "${d}" ok

# 2. The poll gives up loudly when the state never becomes REVOKED.
d="$(new_case timeout)"; run "${d}" STUB_NEVER_REVOKED=1 ROBOTELOS_REVOKE_TIMEOUT=2 -- revoke-check
[ "$(code_of "${d}")" != 0 ] && pass "a version that never becomes REVOKED fails the run" || bad "a timeout exits 0"
has_out "${d}" "not REVOKED within 2 s" && pass "the timeout says what did not happen in how long" || bad "the timeout message: $(cat "${d}/out")"
restored "${d}" timeout; no_leak "${d}" timeout

# 2b. When the CLI fails while polling, the timeout shows the CLI's last error, with the token taken out.
d="$(new_case poll-error)"; run "${d}" STUB_GET_SECRET_ERROR=1 ROBOTELOS_REVOKE_TIMEOUT=2 -- revoke-check
[ "$(code_of "${d}")" != 0 ] && has_out "${d}" "not REVOKED within 2 s" && has_out "${d}" "last CLI error: robotelos: Unauthenticated: the token has expired" \
  && pass "a poll whose CLI calls fail names the last CLI error on timeout" || bad "the poll hid the CLI's error: $(tail -3 "${d}/out")"
restored "${d}" poll-error; no_leak "${d}" poll-error

# 2c. A timeout the tokens would not outlast (Keycloak's default access token lifetime of 300 s) fails before the revoke.
d="$(new_case lifetime)"; run "${d}" ROBOTELOS_REVOKE_TIMEOUT=300 -- revoke-check
[ "$(code_of "${d}")" != 0 ] && has_out "${d}" "would outlast the access tokens (300 s" && has_out "${d}" "lower ROBOTELOS_REVOKE_TIMEOUT" \
  && pass "a timeout longer than the tokens live fails early and says why" || bad "the token lifetime check: code $(code_of "${d}"), $(tail -3 "${d}/out")"
grep -q "^cli revoke alex" "${d}/calls.log" && bad "alex revoked although the tokens would expire during the poll" || pass "nothing is revoked when the tokens would expire during the poll"
restored "${d}" lifetime; no_leak "${d}" lifetime

# 2d. A team account id that is no uuid never reaches SQL.
d="$(new_case bad-team)"; run "${d}" "STUB_TEAM_ACCT=dddddddd-dddd-4ddd-8ddd-dddddddddddd'; DELETE FROM accounts; --" -- revoke-check
[ "$(code_of "${d}")" != 0 ] && has_out "${d}" "gave no account id" && pass "a team id that is no uuid fails the run" || bad "a non-uuid team id: $(tail -3 "${d}/out")"
grep -q "fleet_account_grants" "${d}/calls.log" && bad "a non-uuid team id reached the fleet grant's SQL" || pass "a non-uuid team id never reaches SQL"
restored "${d}" bad-team

# 3. A run that fails while password grants are on still turns them off (token of sam refused).
d="$(new_case halfway)"; run "${d}" STUB_TOKEN_FAIL=sam -- revoke-check
[ "$(code_of "${d}")" != 0 ] && pass "a refused token fails the run" || bad "a refused token exits 0"
grep -q "keycloak enable" "${d}/calls.log" && pass "the failing run had turned password grants on" || bad "the failing run never turned password grants on"
restored "${d}" halfway; no_leak "${d}" halfway

# 4. A failure after the tokens (the grant) fails the run and leaves password grants off.
d="$(new_case grant)"; run "${d}" STUB_GRANT_FAIL=1 -- revoke-check
[ "$(code_of "${d}")" != 0 ] && pass "a refused grant fails the run" || bad "a refused grant exits 0"
grep -q "^cli revoke" "${d}/calls.log" && bad "the run revoked without a version" || pass "without a version nothing is revoked"
restored "${d}" grant; no_leak "${d}" grant

# 5. When Keycloak does not take the restore, the run fails loudly, even after an otherwise good run.
d="$(new_case restore)"; run "${d}" STUB_RESTORE_FAIL=1 -- revoke-check
[ "$(code_of "${d}")" != 0 ] && pass "a restore Keycloak did not take fails the run" || bad "a failed restore exits 0"
has_out "${d}" "directAccessGrantsEnabled is still on" && pass "the failed restore says so" || bad "the failed restore message: $(cat "${d}/out")"
no_leak "${d}" restore

# 6. The negative cases (acceptance 4): if the server lets sam revoke in any of them, or refuses with another text, or
#    writes although it refuses, the run fails and names what it wanted.
for c in "nonmember:STUB_SAM_ALLOWED=nonmember:${TEXT_NOT_MEMBER}" "own:STUB_SAM_ALLOWED=own:${TEXT_NOT_FOUND}" \
  "reporter:STUB_SAM_ALLOWED=reporter:${TEXT_REPORTER}" "generic-text:STUB_SAM_TEXT=generic:${TEXT_NOT_MEMBER}"; do
  name="${c%%:*}"; rest="${c#*:}"; var="${rest%%:*}"; want="${rest#*:}"
  d="$(new_case "sam-${name}")"; run "${d}" "${var}" -- revoke-check
  if [ "$(code_of "${d}")" != 0 ] && { has_out "${d}" "want '${want}'" || has_out "${d}" "but not with '${want}'"; }; then
    pass "sam ${name}: the run fails and names '${want}'"
  else bad "sam ${name}: code $(code_of "${d}"), $(tail -3 "${d}/out")"; fi
  grep -q "^cli revoke alex" "${d}/calls.log" && bad "sam ${name}: alex revoked after a failed negative case" || pass "sam ${name}: the run stops before alex revokes"
  restored "${d}" "sam-${name}"; no_leak "${d}" "sam-${name}"; no_secret_in_argv "${d}" "sam-${name}"
done
# A refusal that still writes one row, of any kind in either account, fails the run and names what changed.
for c in "team-revocations:secret_revocations of the team's version" "team-audit:audit_events secret.revoke of the team account" \
  "team-outbox:outbox_events secret.revoked of the team account" "sam-revocations:secret_revocations of sam's own account" \
  "sam-audit:audit_events secret.revoke of sam's own account" "sam-outbox:outbox_events secret.revoked of sam's own account"; do
  kind="${c%%:*}"; what="${c#*:}"
  d="$(new_case "sam-writes-${kind}")"; run "${d}" STUB_REFUSE_BUT_WRITE="${kind}" -- revoke-check
  [ "$(code_of "${d}")" != 0 ] && has_out "${d}" "sam (not a member of the team) wrote although refused: ${what} went from" \
    && pass "a refusal that still writes (${kind}) fails the run and names ${what}" || bad "a refused revoke that wrote ${kind}: $(tail -3 "${d}/out")"
  restored "${d}" "sam-writes-${kind}"; no_leak "${d}" "sam-writes-${kind}"
done

# 7. verify (acceptance 3 of #335): a missing or superuser revoker login, or none configured, fails with its name.
for c in "missing:STUB_REVOKER_OK=" "superuser:STUB_REVOKER_OK=f" "unconfigured:STUB_REVOKER_ENV=NONE"; do
  name="${c%%:*}"; d="$(new_case "verify-${name}")"; run "${d}" "${c#*:}" -- verify
  if [ "$(code_of "${d}")" != 0 ] && has_out "${d}" "robotelos_fleet_revoker"; then pass "verify fails naming robotelos_fleet_revoker when the login is ${name}"
  else bad "verify with the revoker login ${name}: code $(code_of "${d}"), $(tail -3 "${d}/out")"; fi
done
d="$(new_case verify-ok)"; run "${d}" -- verify
grep -q "writes secret revocations as its own login" "${d}/out" && pass "verify accepts a revoker login that row level security binds" || bad "verify did not pass the revoker check: $(tail -3 "${d}/out")"

# 8. The usage names the subcommand.
out="$(bash "${script}" 2>&1)"; code=$?
[ "${code}" = 2 ] && grep -q "revoke-check" <<<"${out}" && pass "the usage names revoke-check" || bad "usage: ${code} ${out}"

# 9. INT and TERM while password grants are on: the run says so, ignores a second signal of the same kind that arrives
#    while Keycloak is being restored, restores it, reads it back and exits 130 (INT) or 143 (TERM). A background job of
#    a non-interactive bash starts with INT ignored (POSIX), and bash cannot trap a signal that was ignored when it
#    started, so the script would never see the INT. env --default-signal=INT (GNU coreutils 8.31 or later) puts INT back
#    to its default before bash starts. A run without the INT trap also exits 130, so the message and the restore are
#    asserted as well.
env --default-signal=INT true 2>/dev/null || bad "env --default-signal is missing: the INT test needs GNU coreutils 8.31 or later"
for sig in TERM INT; do
  want=143; [ "${sig}" = INT ] && want=130
  d="$(new_case "sig-${sig}")"; run_env "${d}" STUB_HANG_TOKEN=sam STUB_SECOND_SIGNAL="${sig}"
  ( exec env --default-signal=INT "${env_args[@]}" bash "${script}" revoke-check >"${d}/out" 2>&1 ) &
  pid=$!; echo "${pid}" >"${d}/pid"
  for _ in $(seq 1 100); do [ -e "${d}/hanging" ] && break; sleep 0.1; done
  if [ -e "${d}/hanging" ]; then kill -"${sig}" "${pid}"; fi
  wait "${pid}"; code=$?
  [ "${code}" = "${want}" ] && pass "${sig} ends the run with ${want}" || bad "${sig}: exit code ${code}, want ${want}: $(cat "${d}/out")"
  grep -q "^second signal sent$" "${d}/calls.log" && pass "${sig}: a second ${sig} arrived during the restore" || bad "${sig}: the test sent no second signal: $(grep -v '^argv ' "${d}/calls.log" | tr '\n' '|')"
  [ "$(grep -c "revoke-check: interrupted" "${d}/out")" = 1 ] && has_out "${d}" "password grants of the client robotelos-cli are off again" \
    && has_out "${d}" "revoke-check: FAIL" && pass "${sig}: the interrupted run says so once, finishes the restore despite the second ${sig} and fails loudly" \
    || bad "${sig}: the interrupted run's output: $(cat "${d}/out")"
  grep -q "^keycloak read-client$" "${d}/calls.log" && pass "${sig}: the interrupted run read Keycloak's setting back" || bad "${sig}: the interrupted run did not read the setting back"
  restored "${d}" "sig-${sig}"; no_leak "${d}" "sig-${sig}"
done

# The Secrets with passwords (issue #634): kubectl gets each as a manifest on stdin, so no value is in the arguments of
# any process. The stub kubectl records its arguments and keeps what arrives on stdin; the script is sourced (it runs
# nothing when sourced) and its three secret functions are called with marker passwords in the state directory.
d="${tmp}/secrets"; mkdir -p "${d}/bin" "${d}/state" "${d}/stdin"
cat >"${d}/bin/kubectl" <<'EOF'
#!/usr/bin/env bash
echo "argv kubectl: $*" >>"${STUB}/calls.log"
case " $* " in
  *" create namespace "*) printf 'apiVersion: v1\nkind: Namespace\nmetadata:\n  name: x\n';;
  *" apply -f - "*) n="$(ls "${STUB}/stdin" | wc -l | tr -d ' ')"; cat >"${STUB}/stdin/${n}.yaml";;
  *) echo "kubectl unexpected" >>"${STUB}/calls.log"; exit 1;;
esac
EOF
chmod +x "${d}/bin/kubectl"
for c in grafana-admin conversation-db-owner conversation-db-app conversation-db-worker conversation-db-engine \
  release-db-nonprod-writer release-db-nonprod-revoker release-db-prod-owner release-db-prod-writer release-db-prod-revoker; do
  printf 'MARKER-PW-%s\n' "${c}" >"${d}/state/${c}.credential"
done
( export STUB="${d}" PATH="${d}/bin:${PATH}" ROBOTELOS_K8S_INSTALL_STATE="${d}/state"
  # shellcheck source=/dev/null
  source "${script}"
  create_grafana_secret kind-a && create_conversation_db_secret kind-a && create_release_db_secret kind-a nonprod \
    && create_release_db_secret kind-b prod ) >"${d}/out" 2>&1 || bad "the secret functions failed: $(cat "${d}/out")"
grep '^argv kubectl: ' "${d}/calls.log" | grep -q 'MARKER-PW' \
  && bad "a password is an argument of kubectl: $(grep 'MARKER-PW' "${d}/calls.log" | head -1)" \
  || pass "no kubectl call carries a password in its arguments"
grep -q -- '--from-literal' "${d}/calls.log" && bad "a kubectl call still uses --from-literal" || pass "no kubectl call uses --from-literal"
secret_value() { # secret name, key -> the decoded value from the manifest kubectl read on stdin
  local f
  for f in "${d}"/stdin/*.yaml; do
    grep -qx "  name: $1" "${f}" || continue
    awk -v k="  $2:" '/^data:$/{f=1; next} f && /^[^ ]/{f=0} f && index($0, k " ") == 1 {print substr($0, length(k) + 2)}' "${f}" | base64 -d
  done
}
want_secret() { # secret name, key, value
  local got; got="$(secret_value "$1" "$2")"
  [ "${got}" = "$3" ] || { bad "$1 holds $2 = '${got}', want '$3'"; return 1; }
}
h=robotelos-conversation-db
ok=1
want_secret robotelos-grafana-admin admin-password MARKER-PW-grafana-admin || ok=0
o=MARKER-PW-conversation-db-owner a=MARKER-PW-conversation-db-app w=MARKER-PW-conversation-db-worker e=MARKER-PW-conversation-db-engine
for kv in "owner-password=${o}" "owner-url=postgres://robotelos:${o}@${h}:5432/robotelos_data?sslmode=disable" "app-password=${a}" \
  "app-url=postgres://svc_gateway:${a}@${h}:5432/robotelos_data?sslmode=disable" "data-url=postgres://svc_gateway:${a}@${h}:5432/robotelos_data?sslmode=disable" \
  "worker-password=${w}" "worker-url=postgres://svc_gateway_worker:${w}@${h}:5432/robotelos_data?sslmode=disable" \
  "engine-password=${e}" "engine-url=postgres://svc_engine_role:${e}@${h}:5432/robotelos_data?sslmode=disable"; do
  want_secret robotelos-conversation-db "${kv%%=*}" "${kv#*=}" || ok=0
done
# The nonprod fleet shares the gateway database's owner; prod has its own. The manifests come in call order.
for fleet in nonprod prod; do
  if [ "${fleet}" = nonprod ]; then o=MARKER-PW-conversation-db-owner; f="${d}/stdin/3.yaml"; else o=MARKER-PW-release-db-prod-owner; f="${d}/stdin/4.yaml"; fi
  wr="MARKER-PW-release-db-${fleet}-writer" rv="MARKER-PW-release-db-${fleet}-revoker"
  for kv in "owner-password=${o}" "owner-url=postgres://robotelos:${o}@${h}:5432/robotelos_data?sslmode=disable" "writer-password=${wr}" \
    "writer-url=postgres://robotelos_release_writer_login:${wr}@${h}:5432/robotelos_data?sslmode=disable" "revoker-password=${rv}" \
    "revoker-url=postgres://robotelos_fleet_revoker:${rv}@${h}:5432/robotelos_data?sslmode=disable"; do
    got="$(awk -v k="  ${kv%%=*}:" '/^data:$/{f=1; next} f && /^[^ ]/{f=0} f && index($0, k " ") == 1 {print substr($0, length(k) + 2)}' "${f}" 2>/dev/null | base64 -d)"
    [ "${got}" = "${kv#*=}" ] || { bad "robotelos-release-db (${fleet}) holds ${kv%%=*} = '${got}'"; ok=0; }
  done
done
[ "${ok}" = 1 ] && pass "the Grafana, conversation and release database Secrets hold every key with its value"
grep -q 'MARKER-PW' "${d}/out" && bad "a password reached the output: $(cat "${d}/out")" || pass "no password reaches the output of the secret functions"

[ "${fail}" = 0 ] && echo "all k8s-install tests passed" || { echo "k8s-install tests FAILED"; exit 1; }
