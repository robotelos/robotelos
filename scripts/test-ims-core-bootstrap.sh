#!/usr/bin/env bash
# SPDX-FileCopyrightText: 2026 Robotelos contributors
# SPDX-License-Identifier: Apache-2.0

set -euo pipefail

readonly upstream=https://github.com/herlesupreeth/docker_open5gs.git
readonly revision=da68435950ae1a761e5d812aace5b6281b855da2
# Multi-arch OCI index digest of ubuntu:jammy, read on 2026-12-14 as the
# Docker-Content-Digest of registry-1.docker.io/v2/library/ubuntu/manifests/jammy.
readonly ubuntu_jammy=ubuntu:jammy@sha256:b000e69a50ff940390233025e7a337fb8469b509e2334fa4d018ac30f3e18cdb
# PyHSS tag 1.0.2 (a lightweight tag) resolved to this commit on 2026-12-14.
readonly pyhss_commit=71a91f6d9e6b910a74750e266edb7642ca8f9971
# Base images and source revisions are pinned. Packages installed with apt-get
# and pip3 inside the upstream Dockerfiles still float, so a rebuild can differ.
readonly ubuntu_dockerfiles=(ims_base dns mysql pyhss)
readonly mode=${1:-config}
readonly script_dir=$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")" && pwd)
if [[ $# -gt 1 || ( "$mode" != config && "$mode" != boot && "$mode" != cx && "$mode" != register && "$mode" != access && "$mode" != isc ) ]]; then
  printf 'usage: %s [config|boot|cx|register|access|isc]\n' "$0" >&2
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
if [[ "$mode" == register || "$mode" == access || "$mode" == isc ]]; then
  register=true
fi
if [[ "$mode" == access || "$mode" == isc ]]; then
  services+=(pcscf)
fi
started=false
cleanup() {
  local result=$? lines=60
  if [[ "$mode" == isc ]]; then
    lines=180
  fi
  trap - EXIT
  if [[ "$started" == true ]]; then
    if (( result != 0 )); then
      "${compose[@]}" logs --tail "$lines" "${services[@]}" >&2 || true
    fi
    "${compose[@]}" down --volumes || result=1
  fi
  rm -rf -- "$work"
  exit "$result"
}
trap cleanup EXIT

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

if [[ "$mode" == access || "$mode" == isc ]]; then
  # The isolated SIP/AKA fixture has no access bearer, PCRF, or IPsec stack.
  # Each define must exist once, so a changed upstream config fails the run.
  for define in WITH_RX WITH_IPSEC FORCE_RTPRELAY; do
    replace_once "$source_dir/pcscf/pcscf.cfg" "#!define $define" "##!define $define"
  done
fi

if [[ "$mode" == isc ]]; then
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

# This proves the configured S-CSCF process is accepting RPC after startup.
# It does not assert successful Cx registration, iFC invocation, or media.
for attempt in {1..30}; do
  if "${compose[@]}" exec -T scscf kamcmd -s unix:/var/run/kamailio/kamailio_ctl core.version; then
    "${compose[@]}" ps --status running "${services[@]}"
    if [[ "$mode" == cx || "$register" == true ]]; then
      if [[ "$register" == true ]]; then
        wait_for_cx_peer icscf
        wait_for_cx_peer scscf
        if [[ "$mode" == access || "$mode" == isc ]]; then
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
        if [[ "$mode" == isc ]]; then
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
    exit 0
  fi
  sleep 4
done
printf 'S-CSCF did not become ready\n' >&2
"${compose[@]}" ps --all "${services[@]}" >&2
exit 1
