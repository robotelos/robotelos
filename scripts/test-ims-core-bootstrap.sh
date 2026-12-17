#!/usr/bin/env bash
# SPDX-FileCopyrightText: 2026 Robotelos contributors
# SPDX-License-Identifier: Apache-2.0

set -euo pipefail

readonly upstream=https://github.com/herlesupreeth/docker_open5gs.git
readonly revision=da68435950ae1a761e5d812aace5b6281b855da2
# Multi-arch OCI index digest of ubuntu:jammy, read on 2026-12-14 as the
# Docker-Content-Digest of registry-1.docker.io/v2/library/ubuntu/manifests/jammy.
readonly ubuntu_jammy=ubuntu:jammy@sha256:b000e69a50ff940390233025e7a337fb8469b509e2334fa4d018ac30f3e18cdb
readonly redis_image=redis@sha256:8ee762cfc4d740ebe5f1371b108487a129cf5fd68b40156d183fc17f0ae512dc
# PyHSS tag 1.0.2 (a lightweight tag) resolved to this commit on 2026-12-14.
readonly pyhss_commit=71a91f6d9e6b910a74750e266edb7642ca8f9971
# Base images and source revisions are pinned. Packages installed with apt-get
# and pip3 inside the upstream Dockerfiles still float, so a rebuild can differ.
readonly ubuntu_dockerfiles=(ims_base dns mysql pyhss)
readonly mode=${1:-config}
readonly script_dir=$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")" && pwd)
if [[ $# -gt 1 || ( "$mode" != config && "$mode" != boot && "$mode" != cx && "$mode" != register && "$mode" != access && "$mode" != isc && "$mode" != speech ) ]]; then
  printf 'usage: %s [config|boot|cx|register|access|isc|speech]\n' "$0" >&2
  exit 2
fi

work=$(mktemp -d)
project="robotelos-ims-${work##*.}"
project=${project,,}
source_dir="$work/source"
override="$work/compose.local.yaml"
compose=(docker compose --project-name "$project" --env-file "$source_dir/.env" -f "$source_dir/4g-volte-deploy.yaml" -f "$override")
services=(dns mysql pyhss icscf scscf)
register=false
# access also starts the P-CSCF, as also adds the Application Server. speech is as with real phone audio: see start_speech.
access=false as=false
case "$mode" in
  register) register=true ;;
  access) register=true access=true ;;
  isc | speech) register=true access=true as=true ;;
esac
if [[ "$access" == true ]]; then
  services+=(pcscf)
fi
started=false
cleanup() {
  local result=$? lines=60
  if [[ "$as" == true ]]; then
    lines=180
  fi
  trap - EXIT
  if [[ "$started" == true ]]; then
    if [[ "$mode" == speech ]]; then
      stop_speech || true
    fi
    if (( result != 0 )); then
      "${compose[@]}" logs --tail "$lines" "${services[@]}" >&2 || true
    fi
    "${compose[@]}" down --volumes || result=1
  fi
  rm -rf -- "$work"
  exit "$result"
}
trap cleanup EXIT

# stop_speech lets the phones hang up and write their files, and keeps these and the logs outside of the containers.
stop_speech() {
  local attempt keep="${ROBOTELOS_PHONE_RESULTS:-${TMPDIR:-/tmp}/$project}"
  "${compose[@]}" exec -T pyhss pkill -TERM -f '^/tmp/robotelos-phone-caller' || true
  for attempt in {1..90}; do
    "${compose[@]}" exec -T pyhss pgrep -f '^/tmp/robotelos-phone-caller' >/dev/null || break
    sleep 1
  done
  mkdir -p "$keep"
  for file in recordings phone-caller.log ims-as.log; do
    "${compose[@]}" cp "pyhss:/tmp/robotelos-$file" "$keep/$file" >/dev/null 2>&1 || true
  done
  docker logs "${project}-asterisk" >"$keep/asterisk.log" 2>&1 || true
  docker rm --force "${project}-asterisk" >/dev/null 2>&1 || true
  docker image rm "${project}-asterisk" >/dev/null 2>&1 || true
  printf 'Recordings and logs of the spoken calls: %s\n' "$keep"
}

git init --quiet "$source_dir"
git -C "$source_dir" fetch --quiet --depth=1 "$upstream" "$revision"
git -C "$source_dir" checkout --quiet --detach FETCH_HEAD
test "$(git -C "$source_dir" rev-parse HEAD)" = "$revision"

# replace_once FILE OLD NEW replaces the only line equal to OLD. It fails when
# the pinned upstream file no longer has exactly one such line.
replace_once() {
  local file=$1 old=$2 new=$3 count
  count=$(grep -cFx -- "$old" "$file" || true)
  if [[ "$count" != 1 ]]; then
    printf 'patch did not match %s: expected one line "%s", found %s\n' "$file" "$old" "$count" >&2
    return 1
  fi
  OLD=$old NEW=$new awk '$0 == ENVIRON["OLD"] { print ENVIRON["NEW"]; next } { print }' "$file" >"$file.patched"
  mv -- "$file.patched" "$file"
  if [[ "$(grep -cFx -- "$new" "$file" || true)" != 1 ]]; then
    printf 'patch was not applied to %s\n' "$file" >&2
    return 1
  fi
}

for image in "${ubuntu_dockerfiles[@]}"; do
  replace_once "$source_dir/$image/Dockerfile" 'FROM ubuntu:jammy' "FROM $ubuntu_jammy"
done
replace_once "$source_dir/pyhss/Dockerfile" \
  '    cd pyhss && git checkout tags/1.0.2' \
  "    cd pyhss && git checkout --detach $pyhss_commit && test \"\$(git rev-parse HEAD)\" = $pyhss_commit"

# packages.redis.io refuses its key file since 2026-12-16. PyHSS needs BLMPOP, so Redis 7: Ubuntu 22.04 has 6. The program
# comes from the official image of Redis 7.2, the last version with the BSD license.
replace_once "$source_dir/pyhss/Dockerfile" \
  'RUN curl -fsSL https://packages.redis.io/gpg | gpg --dearmor -o /usr/share/keyrings/redis-archive-keyring.gpg && \' \
  "COPY --from=$redis_image /usr/local/bin/redis-server /usr/local/bin/redis-cli /usr/local/bin/"
replace_once "$source_dir/pyhss/Dockerfile" \
  '    echo "deb [signed-by=/usr/share/keyrings/redis-archive-keyring.gpg] https://packages.redis.io/deb $(lsb_release -cs) main" | tee /etc/apt/sources.list.d/redis.list && \' \
  'RUN : && \'
replace_once "$source_dir/pyhss/Dockerfile" \
  '    apt-get install -y --no-install-recommends redis' \
  '    apt-get install -y --no-install-recommends libssl3 && redis-server --version'

cat >"$override" <<EOF
services:
  dns:
    container_name: !reset null
    image: ${project}-dns
  mysql:
    container_name: !reset null
    image: ${project}-mysql
  pyhss:
    container_name: !reset null
    image: ${project}-pyhss
    ports: !reset []
    networks:
      default:
        aliases: [robotelos-ims-as]
  icscf:
    container_name: !reset null
    image: ${project}-kamailio
  scscf:
    container_name: !reset null
    image: ${project}-kamailio
  pcscf:
    container_name: !reset null
    image: ${project}-kamailio
    privileged: false
    cap_add: !reset []
    depends_on: !override [dns, mysql, icscf, scscf]
networks:
  default:
    name: ${project}-network
volumes:
  dbdata:
    name: ${project}-db
EOF
if [[ "$mode" == speech ]]; then
  # The scenario runner on this machine reaches the phones. The phones reach the agent and the speech server on this machine.
  cat >"$work/compose.speech.yaml" <<EOF
services:
  pyhss:
    ports: !override ["127.0.0.1:${ROBOTELOS_PHONE_PORT:-8095}:8095"]
    extra_hosts: ["host.docker.internal:host-gateway"]
EOF
  compose+=(-f "$work/compose.speech.yaml")
fi

"${compose[@]}" config --quiet "${services[@]}"
printf 'Resolved pinned IMS control-plane services at %s\n' "$revision"
if [[ "$mode" == config ]]; then
  exit 0
fi

if [[ "$mode" == cx || "$register" == true ]]; then
  # The Cx test needs an XSD validator inside the disposable HSS container.
  cat >>"$source_dir/pyhss/Dockerfile" <<'DOCKERFILE'

RUN apt-get update && apt-get install -y --no-install-recommends python3-lxml \
    && rm -rf /var/lib/apt/lists/*
DOCKERFILE
fi

if [[ "$register" == true ]]; then
  # The upstream release publishes a static Linux x86-64 executable.
  test "$(uname -m)" = x86_64
  curl --fail --silent --show-error --location --retry 3 \
    https://github.com/SIPp/sipp/releases/download/v3.8.0/sipp --output "$work/sipp"
  printf '%s  %s\n' e4093db1f461b36404e0355a2d72618fd7423419d1fe7e8d5299f0a728629a1d "$work/sipp" | sha256sum --check
  chmod +x "$work/sipp"
fi

if [[ "$access" == true ]]; then
  # The isolated SIP/AKA fixture has no access bearer, PCRF, or IPsec stack.
  # Each define must exist once, so a changed upstream config fails the run.
  for define in WITH_RX WITH_IPSEC FORCE_RTPRELAY; do
    replace_once "$source_dir/pcscf/pcscf.cfg" "#!define $define" "##!define $define"
  done
fi

if [[ "$as" == true ]]; then
  # The pinned reference dialplan arms the failure route after ims_isc sends
  # the request. Arm it before forwarding and clear it for ordinary routing.
  python3 - "$source_dir/scscf/kamailio_scscf.cfg" <<'PYTHON'
from pathlib import Path
import sys

path = Path(sys.argv[1])
config = path.read_text()
before = (
    '\tif (isc_match_filter("orig", "location")) {\n'
    '\t\tt_on_failure("isc_orig_failure");\n'
    '\t\txlog("Orig - msg was fwded to AS\\n");\n'
    '\t\texit;\n'
    '\t}\n'
)
after = (
    '\tt_on_failure("isc_orig_failure");\n'
    + before.replace('\t\tt_on_failure("isc_orig_failure");\n', '')
    + '\tt_on_failure("0");\n'
)
if config.count(before) != 1:
    raise SystemExit("pinned S-CSCF originating ISC route changed")
config = config.replace(before, after)
start = config.index("failure_route[isc_orig_failure]")
end = config.index("\n}", start)
failure_route = config[start:end]
match = '\t\tif (isc_from_as("origfail")) {'
forward = '\t\tt_relay();'
if failure_route.count(match) != 1 or failure_route.count(forward) != 1:
    raise SystemExit("pinned S-CSCF originating failure route changed")
failure_route = failure_route.replace(
    match, '\t\tif ($rc != -1 || t_is_canceled()) {\n\t\t\texit;\n\t\t}\n\n' + match,
)
failure_route = failure_route.replace(
    forward, '\t\tt_on_failure("0");\n\t\tresetdsturi();\n\t\tappend_branch();\n' + forward,
)
path.write_text(config[:start] + failure_route + config[end:])
PYTHON
fi

docker build --tag "${project}-kamailio" "$source_dir/ims_base"
"${compose[@]}" build dns mysql pyhss
for image in "${project}-kamailio" "${project}-dns" "${project}-mysql" "${project}-pyhss"; do
  printf 'Built %s %s\n' "$image" "$(docker image inspect --format '{{.Id}}' "$image")"
done
started=true
"${compose[@]}" up --wait --wait-timeout 180 "${services[@]}"

wait_for_cx_peer() {
  local service=$1 peers=
  for attempt in {1..30}; do
    if peers=$("${compose[@]}" exec -T "$service" \
      kamcmd -s unix:/var/run/kamailio/kamailio_ctl cdp.list_peers 2>&1) \
      && grep -Eq 'State:[[:space:]]+[IR]_Open' <<<"$peers" \
      && grep -Fq '16777216:10415' <<<"$peers"; then
      printf '%s has an open Diameter Cx peer\n' "$service"
      return 0
    fi
    sleep 4
  done
  printf '%s did not open a Diameter Cx peer:\n%s\n' "$service" "$peers" >&2
  return 1
}

# start_speech adds what a spoken call needs after the three subscribers are registered: the Application Server, Asterisk
# as the room that both people call, and the phones (voice/cmd/phone-caller). All run in the network namespace of pyhss,
# whose address the registrations name. The lab stays up until it is stopped with Ctrl-C or SIGTERM.
start_speech() {
  local pyhss password config="$work/asterisk"
  pyhss=$("${compose[@]}" ps --quiet pyhss)
  password=$(openssl rand -hex 24)
  mkdir -p "$config"
  cat >"$config/http.conf" <<'EOF'
[general]
enabled = yes
bindaddr = 127.0.0.1
bindport = 8088
EOF
  cat >"$config/ari.conf" <<EOF
[general]
enabled = yes
[phone-lab]
type = user
read_only = no
password = ${password}
EOF
  # The P-CSCF sends large requests over TCP.
  cat >"$config/pjsip.conf" <<'EOF'
[udp]
type = transport
protocol = udp
bind = 0.0.0.0:5094
[tcp]
type = transport
protocol = tcp
bind = 0.0.0.0:5094
[core]
type = endpoint
context = robotelos-lab
disallow = all
allow = ulaw
direct_media = no
timers = no
[core-identify]
type = identify
endpoint = core
match = ${PCSCF}
EOF
  sed -i "s/\${PCSCF}/$("${compose[@]}" exec -T pyhss printenv PCSCF_IP)/" "$config/pjsip.conf"
  cat >"$config/extensions.conf" <<'EOF'
[robotelos-lab]
exten => _X.,1,Answer()
same => n,Stasis(robotelos-lab)
same => n,Hangup()
EOF
  docker build --quiet --tag "${project}-asterisk" - <"$script_dir/testdata/ims-lab/asterisk.Dockerfile"
  docker create --name "${project}-asterisk" --network "container:$pyhss" "${project}-asterisk" >/dev/null
  for file in http ari pjsip extensions; do
    docker cp --quiet "$config/$file.conf" "${project}-asterisk:/etc/asterisk/$file.conf"
  done
  docker start "${project}-asterisk" >/dev/null

  # A shell reads this file, so each value is quoted.
  printf '%s=%q\n' \
    ROBOTELOS_PHONE_FILE /tmp/robotelos-phones.json \
    ROBOTELOS_PHONE_ARI http://127.0.0.1:8088/ari \
    ROBOTELOS_PHONE_ARI_USER phone-lab \
    ROBOTELOS_PHONE_ARI_PASSWORD "$password" \
    ROBOTELOS_PHONE_SPEACHES_URL "${ROBOTELOS_PHONE_SPEACHES_URL:-http://host.docker.internal:8000/v1}" \
    ROBOTELOS_PHONE_ALLOWED_URL "${ROBOTELOS_PHONE_ALLOWED_URL:-ws://host.docker.internal:8787/v1/ws}" \
    ROBOTELOS_PHONE_RECORDINGS /tmp/robotelos-recordings \
    ROBOTELOS_PHONE_LISTEN 0.0.0.0:8095 \
    ROBOTELOS_PHONE_TOKEN "${ROBOTELOS_PHONE_TOKEN:?the token that the scenario runner sends}" >"$work/phone.env"
  "${compose[@]}" cp "${ROBOTELOS_PHONE_CALLER_BINARY:?build voice/cmd/phone-caller first}" pyhss:/tmp/robotelos-phone-caller
  "${compose[@]}" cp "$work/phone.env" pyhss:/tmp/robotelos-phone.env
  "${compose[@]}" exec -T -d pyhss sh -c 'set -a; . /tmp/robotelos-ims-as.env; exec /tmp/robotelos-ims-as >/tmp/robotelos-ims-as.log 2>&1'
  "${compose[@]}" exec -T -d pyhss sh -c 'set -a; . /tmp/robotelos-phone.env; exec /tmp/robotelos-phone-caller >/tmp/robotelos-phone-caller.log 2>&1'
  for attempt in {1..30}; do
    if "${compose[@]}" exec -T pyhss sh -c 'curl --fail --silent http://127.0.0.1:8091/readyz && curl --fail --silent http://127.0.0.1:8095/healthz' >/dev/null \
      && docker exec "${project}-asterisk" asterisk -rx 'core waitfullybooted' >/dev/null; then
      printf 'Spoken calls ready: project %s, phones at 127.0.0.1:%s\n' "$project" "${ROBOTELOS_PHONE_PORT:-8095}"
      while docker inspect --format '{{.State.Running}}' "${project}-asterisk" | grep -q true; do
        sleep 2
      done
      printf 'Asterisk stopped\n' >&2
      return 1
    fi
    sleep 1
  done
  "${compose[@]}" exec -T pyhss sh -c 'tail -n 40 /tmp/robotelos-ims-as.log /tmp/robotelos-phone-caller.log' >&2
  printf 'the phones or the Application Server did not become ready\n' >&2
  return 1
}

# This proves the configured S-CSCF process is accepting RPC after startup.
# It does not assert successful Cx registration, iFC invocation, or media.
for attempt in {1..30}; do
  if "${compose[@]}" exec -T scscf kamcmd -s unix:/var/run/kamailio/kamailio_ctl core.version; then
    "${compose[@]}" ps --status running "${services[@]}"
    if [[ "$mode" == cx || "$register" == true ]]; then
      if [[ "$register" == true ]]; then
        wait_for_cx_peer icscf
        wait_for_cx_peer scscf
        if [[ "$access" == true ]]; then
          pcscf_ready=false
          for probe in {1..20}; do
            if "${compose[@]}" exec -T pcscf kamcmd -s unix:/var/run/kamailio/kamailio_ctl core.version; then
              pcscf_ready=true
              break
            fi
            sleep 3
          done
          if [[ "$pcscf_ready" != true ]]; then
            printf 'P-CSCF did not become ready\n' >&2
            exit 1
          fi
        fi
        if [[ "$as" == true ]]; then
          "${compose[@]}" cp "${ROBOTELOS_IMS_AS_BINARY:?build cmd/robotelos-ims-as first}" pyhss:/tmp/robotelos-ims-as
          "${compose[@]}" cp "$script_dir/testdata/ims-lab/uac.xml" pyhss:/tmp/robotelos-isc-uac.xml
          "${compose[@]}" cp "$script_dir/testdata/ims-lab/uas.xml" pyhss:/tmp/robotelos-isc-uas.xml
        fi
        "${compose[@]}" cp "$work/sipp" pyhss:/tmp/robotelos-sipp
        "${compose[@]}" cp "$script_dir/test-ims-register.xml" pyhss:/tmp/robotelos-register.xml
      fi
      "${compose[@]}" cp "$source_dir/scscf/CxDataType_Rel7.xsd" pyhss:/tmp/CxDataType_Rel7.xsd
      # The script arrives on stdin, so Python looks for this module in the working directory.
      "${compose[@]}" cp "$script_dir/robotelos_ims_lab_proof.py" pyhss:/pyhss/services/robotelos_ims_lab_proof.py
      "${compose[@]}" exec -T -w /pyhss/services pyhss python3 - /tmp/CxDataType_Rel7.xsd "$mode" \
        < "$script_dir/test-ims-cx-profiles.py"
    fi
    if [[ "$mode" == speech ]]; then
      start_speech
    fi
    exit 0
  fi
  sleep 4
done
printf 'S-CSCF did not become ready\n' >&2
"${compose[@]}" ps --all "${services[@]}" >&2
exit 1
