#!/usr/bin/env bash
# SPDX-FileCopyrightText: 2026 Robotelos contributors
# SPDX-License-Identifier: Apache-2.0
#
# The xphone-go spike of robotelos/robotelos#687. Test-only: it never changes go.mod or go.sum.
#
#   bash scripts/test-xphone-spike.sh [audit|lab|ims|all]   (default: all = audit + lab)
#
# audit  temporary module file with xphone-go, module diff against the root, go-licenses with the spike tag and
#        module file, govulncheck -test, static CGO-free linux/amd64 test binary
# lab    private Asterisk and the phones on their own Docker network; capture-based marker check
# ims    the Kamailio/PyHSS lab (project rt687, prefix 172.24.10): xphone REGISTER with AKA, then a call with
#        Service-Route after SIPp registered the line. Needs the lab images (it builds them through Compose).
#
# Outputs go to XPHONE_SPIKE_OUT, by default a new temporary directory outside the repository.
set -euo pipefail

root="$(cd "$(dirname "$0")/.." && pwd)"
cd "$root"
mode="${1:-all}"
version=v0.7.0
spike=./scripts/testdata/xphone-spike
out="${XPHONE_SPIKE_OUT:-$(mktemp -d "${TMPDIR:-/tmp}/xphone-spike.XXXXXX")}"
mkdir -p "$out"
echo "outputs: $out"
export GOFLAGS= GOTELEMETRY=off
# go.mod pins the toolchain (go1.27.5). go-licenses and govulncheck must see the GOROOT of that toolchain, or they
# report the standard library as packages without module info (go-licenses) or as an older Go (govulncheck).
GOROOT="$(go env GOROOT)"
export GOROOT
# Docker on Windows (Git Bash) needs Windows paths for volumes and no path conversion of container paths.
hostpath() { if command -v cygpath >/dev/null; then cygpath -m "$1"; else printf '%s' "$1"; fi; }
export MSYS_NO_PATHCONV=1
mod="$out/spike.mod"

prepare_module() {
  if [[ -f "$mod" ]]; then return; fi
  cp go.mod "$mod"
  cp go.sum "$out/spike.sum"
  go get -modfile="$mod" "github.com/x-phone/xphone-go@$version" 2>&1 | tee "$out/go-get.txt"
}

audit() {
  prepare_module
  local status=0
  go list -m all | sort > "$out/modules-root.txt"
  go list -modfile="$mod" -m all | sort > "$out/modules-spike.txt"
  diff "$out/modules-root.txt" "$out/modules-spike.txt" > "$out/modules.diff" || true
  echo "--- module diff (root < > spike)"; cat "$out/modules.diff"
  if grep -q '^<' "$out/modules.diff"; then
    echo "FAIL: a root module changed version (possible downgrade)"; status=1
  else
    echo "OK: no root module changed version; only additions"
  fi
  for m in github.com/x-phone/xphone-go github.com/emiago/sipgo github.com/pion/rtp github.com/gobwas/ws github.com/gotranspile/g722 github.com/icholy/digest; do
    printf '%s root=%s spike=%s\n' "$m" "$(go list -m -f '{{.Version}}' "$m" 2>/dev/null || echo none)" \
      "$(go list -modfile="$mod" -m -f '{{.Version}}' "$m")"
  done | tee "$out/resolved.txt"
  ws="$(go list -modfile="$mod" -m -f '{{.Version}}' github.com/gobwas/ws)"
  if [[ "$(printf '%s\nv1.5.0\n' "$ws" | sort -V | head -1)" != v1.5.0 ]]; then echo "FAIL: gobwas/ws $ws < v1.5.0"; status=1; fi
  go list -modfile="$mod" -tags xphone_spike -test -deps -f '{{if not .Standard}}{{.ImportPath}}{{end}}' "$spike" \
    | sort -u > "$out/packages.txt"
  echo "--- packages of the added modules linked into the test binary (all packages: packages.txt)"
  grep -E '^github.com/(x-phone|gotranspile|icholy|emiago)' "$out/packages.txt" | sed 's/^/  /'
  # go-licenses and govulncheck load packages through golang.org/x/tools and reject GOFLAGS=-modfile
  # ("build flag -modfile only valid when using modules"). They run on a copy of the tracked Go sources whose
  # go.mod and go.sum are spike.mod and spike.sum: the same module graph, outside the repository.
  tree="$out/audit-tree"
  rm -rf "$tree"; mkdir -p "$tree"
  git ls-files -z -- '*.go' | tar --null -T - -cf - | tar -xf - -C "$tree"
  mkdir -p "$tree/scripts/testdata/xphone-spike"
  cp "$spike"/*.go "$tree/scripts/testdata/xphone-spike/"
  cp "$mod" "$tree/go.mod"; cp "$out/spike.sum" "$tree/go.sum"

  allowed="$(awk -F "'" '/^[$]allowed = / {print $2}' scripts/dependency-licenses.ps1)"
  test -n "$allowed"
  echo "--- go-licenses (tag xphone_spike, include_tests, go.mod = spike.mod in the audit tree; allowlist $allowed)"
  (cd "$tree" && GOFLAGS=-tags=xphone_spike go-licenses report --include_tests "$spike" --ignore github.com/robotelos/robotelos \
    > "$out/licenses.csv" 2> "$out/licenses-report.err") || true
  cat "$out/licenses.csv"
  set +e
  (cd "$tree" && GOFLAGS=-tags=xphone_spike go-licenses check --include_tests "$spike" --allowed_licenses "$allowed" \
    --ignore github.com/robotelos/robotelos > "$out/license-check.txt" 2>&1)
  lic=$?
  set -e
  grep -v 'contains non-Go code\|\.s\s*$' "$out/license-check.txt" || true
  echo "license check exit status: $lic"
  echo "$lic" > "$out/license-check.status"

  echo "--- govulncheck -test ($(govulncheck -version 2>/dev/null | grep -i 'scanner' | head -1))"
  set +e
  (cd "$tree" && govulncheck -test -tags xphone_spike "$spike" > "$out/govulncheck.txt" 2>&1)
  vuln=$?
  set -e
  tail -15 "$out/govulncheck.txt"
  echo "govulncheck exit status: $vuln"

  echo "--- static CGO-free linux/amd64 test binary"
  CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go test -c -tags xphone_spike -modfile="$mod" -o "$out/xphone-spike.test" "$spike"
  go version -m "$out/xphone-spike.test" | grep -E 'CGO_ENABLED|GOOS|GOARCH|x-phone|sipgo|g722' | tee "$out/binary-info.txt"
  if git diff --quiet -- go.mod go.sum; then echo "OK: root go.mod and go.sum unchanged"; else echo "FAIL: go.mod/go.sum changed"; status=1; fi
  return "$status"
}

images() {
  docker build -q --target asterisk -t xphone687-asterisk:local "$spike" >/dev/null
  docker build -q --target runner -t xphone687-runner:local "$spike" >/dev/null
}

lab_down() {
  docker rm -f xphone687-asterisk xphone687-runner >/dev/null 2>&1 || true
  docker network rm xphone687 >/dev/null 2>&1 || true
}

lab() {
  [[ -f "$out/xphone-spike.test" ]] || audit
  images
  lab_down
  trap lab_down EXIT
  cp "$spike/in-container.sh" "$out/"
  docker network create --subnet 172.29.87.0/24 xphone687 >/dev/null
  docker run -d --name xphone687-asterisk --network xphone687 --ip 172.29.87.10 xphone687-asterisk:local >/dev/null
  for _ in $(seq 60); do
    docker exec xphone687-asterisk asterisk -rx 'pjsip show endpoints' 2>/dev/null | grep -q 'Endpoint:  bob' && break
    sleep 1
  done
  docker exec xphone687-asterisk asterisk -rx 'core show version' | tee "$out/asterisk-version.txt"
  local status=0
  docker run --rm --name xphone687-runner --network xphone687 --ip 172.29.87.20 -v "$(hostpath "$out"):/out" \
    -e XPHONE_SPIKE_ASTERISK=172.29.87.10:5060 -e XPHONE_SPIKE_LOCAL_IP=172.29.87.20 -e XPHONE_SPIKE_OUT=/out \
    xphone687-runner:local bash /out/in-container.sh lab.pcap '^TestAsteriskLab$' 2>&1 | tee "$out/lab-test.txt" || status=1
  sleep 2
  docker exec xphone687-asterisk asterisk -rx 'core show channels count' | tee "$out/asterisk-channels-after.txt"
  docker exec xphone687-asterisk asterisk -rx 'pjsip show contacts' | tee "$out/asterisk-contacts-after.txt"
  docker exec xphone687-asterisk cat /var/log/asterisk/full > "$out/asterisk-sip.log"
  grep -q '^0 active channels' "$out/asterisk-channels-after.txt" || { echo "FAIL: Asterisk channels remain"; status=1; }
  if grep -Eq 'Contact: +(alice|bob)/' "$out/asterisk-contacts-after.txt"; then echo "FAIL: Asterisk contacts remain"; status=1; fi
  # The direct probe runs over loopback in the runner container; its Contact headers come from the capture.
  docker run --rm -v "$(hostpath "$out"):/out" xphone687-runner:local tcpdump -r /out/lab.pcap -A -n \
    "src host 172.29.87.20 and dst host 172.29.87.20 and udp" 2>/dev/null \
    | grep -E "^[0-9:.]+ .* IP |^(INVITE|ACK|BYE|SIP/2.0|Contact|CSeq)" > "$out/direct-probe-wire.txt" || true
  echo "--- direct probe on the wire"; head -12 "$out/direct-probe-wire.txt"
  docker run --rm -v "$(hostpath "$out"):/out" -e XPHONE_SPIKE_OUT=/out -e XPHONE_SPIKE_PCAP=/out/lab.pcap \
    xphone687-runner:local /out/xphone-spike.test -test.run '^(TestCaptureEvidence|TestDetector)$' -test.v -test.count=1 \
    2>&1 | tee "$out/capture-test.txt" || status=1
  lab_down
  trap - EXIT
  return "$status"
}

compose() { docker compose -p rt687 -f deploy/ims-lab/compose.yaml "$@"; }

ims_down() {
  docker rm -f xphone687-ims >/dev/null 2>&1 || true
  compose down --volumes >/dev/null 2>&1 || true
}

ims() {
  [[ -f "$out/xphone-spike.test" ]] || audit
  export IMS_LAB_PREFIX=172.24.10 IMS_LAB_RESULTS
  IMS_LAB_RESULTS="$(hostpath "$out/ims-lab-results")"
  mkdir -p "$out/ims-lab-results"
  docker build -q --target runner -t xphone687-runner:local "$spike" >/dev/null
  cp "$spike/ims-in-container.sh" "$out/"
  compose build
  ims_down
  trap ims_down EXIT
  up() {
    for attempt in 1 2 3; do
      if compose up -d --no-build --pull never --wait --wait-timeout 300; then return 0; fi
      echo "lab start attempt $attempt failed (known pyhss healthcheck race, PR 694); starting again"
      compose ps -a
    done
    return 1
  }
  up
  mapfile -t imsis < <(compose exec -T runner python3 -B /opt/robotelos-tests/testdata/xphone-spike/ims_provision.py 3 | tr -d '\r')
  echo "synthetic subscribers: ${imsis[*]}"
  local domain=ims.mnc001.mcc001.3gppnetwork.org status=0
  # xphone runs in its own container on an unused lab address (.40).
  docker run -d --name xphone687-ims --network rt687_default --ip 172.24.10.40 -v "$(hostpath "$out"):/out" \
    -e XPHONE_SPIKE_OUT=/out -e XPHONE_IMS_PCSCF=172.24.10.21:5060 -e XPHONE_IMS_DOMAIN="$domain" \
    -e XPHONE_IMS_CALLEE="${imsis[2]}" xphone687-runner:local sleep 900 >/dev/null
  echo "--- (b) xphone REGISTER through the P-CSCF, subscriber ${imsis[0]}"
  docker exec -e XPHONE_IMS_IMSI="${imsis[0]}" xphone687-ims bash /out/ims-in-container.sh ims-register '^TestIMSRegisterAKA$' \
    2>&1 | tee "$out/ims-register-test.txt" || status=1
  echo "--- (c) SIPp registers subscriber ${imsis[1]} from the xphone address; xphone places the call"
  # SIPp 3.7.2 of Ubuntu rejects the AKA keyword in an injection field, so the lab's own pinned SIPp (3.8.0) runs
  # in the network namespace of the xphone container: the registration comes from 172.24.10.40:5094.
  docker run --rm --network container:xphone687-ims -v "$(hostpath "$out"):/out" \
    -v "$(hostpath "$root/scripts"):/scripts:ro" --entrypoint bash rt687-runner:local -c "
      printf 'SEQUENTIAL\n%s;%s;[authentication username=%s@%s aka_K=0x465b5ce8b199b49faa5f0a2ee238a6bc aka_OP=0xcdc202d5123e20f62b6d676ac72cb318]\n' \
        ${imsis[1]} $domain ${imsis[1]} $domain > /tmp/line.csv
      sipp 172.24.10.21:5060 -sf /scripts/test-ims-register.xml -key lab_visited_header '' -inf /tmp/line.csv \
        -i 172.24.10.40 -p 5094 -trace_msg -message_file /out/ims-call-sipp-register.log -m 1 -nostdin \
        -timeout 45 -timeout_error -trace_err -error_file /out/ims-call-sipp-errors.log > /out/ims-call-sipp.txt 2>&1" \
    && echo "SIPp registration: passed" || { echo "SIPp registration: failed"; status=1; }
  route="$(grep -i '^Service-Route:' "$out/ims-call-sipp-register.log" | tail -1 | sed 's/^[^:]*:[[:space:]]*//' | tr -d '\r')"
  echo "Service-Route: $route"
  if [[ -n "$route" ]]; then
    docker exec -e XPHONE_IMS_IMSI="${imsis[1]}" -e XPHONE_IMS_SERVICE_ROUTE="$route" xphone687-ims \
      bash /out/ims-in-container.sh ims-call '^TestIMSCallServiceRoute$' 2>&1 | tee "$out/ims-call-test.txt" || status=1
  fi
  docker rm -f xphone687-ims >/dev/null
  compose logs --no-color pcscf icscf scscf > "$out/ims-core.log" 2>&1 || true
  compose logs --no-color pyhss > "$out/ims-pyhss.log" 2>&1 || true
  ims_down
  trap - EXIT
  echo "--- remains of rt687 (expect none)"
  docker ps -a --format '{{.Names}}' | grep '^rt687-' || echo "no rt687 containers"
  docker network ls --format '{{.Name}}' | grep '^rt687' || echo "no rt687 networks"
  docker volume ls --format '{{.Name}}' | grep '^rt687' || echo "no rt687 volumes"
  return "$status"
}

case "$mode" in
  audit) audit ;;
  lab) lab ;;
  ims) ims ;;
  all) rc=0; audit || rc=1; lab || rc=1; exit "$rc" ;;
  *) echo "usage: $0 [audit|lab|ims|all]" >&2; exit 2 ;;
esac
