#!/usr/bin/env bash
# SPDX-FileCopyrightText: 2026 Robotelos contributors
# SPDX-License-Identifier: Apache-2.0

# Test of scripts/chart-registry-check.sh with a fake `helm` and a fake `curl` on PATH. The fake helm keeps a directory
# as its registry and stores a pushed chart under its version with + written as _ (as a real registry does).
# Run: make release-scripts-test
set -uo pipefail
here="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
# shellcheck source=scripts/release-test-lib.sh
source "$here/release-test-lib.sh"
work="$(mktemp -d)"
trap 'rm -rf "$work"' EXIT

script="$here/chart-registry-check.sh"
fakebin="$work/fakebin"
mkdir -p "$fakebin"
export FAKE_LOG="$work/calls.log" FAKE_REG="$work/reg"
cat >"$fakebin/helm" <<'FAKE'
#!/usr/bin/env bash
echo "helm $*" >>"$FAKE_LOG"
args=("$@")
opt() { local i; for ((i = 0; i < ${#args[@]}; i++)); do [ "${args[i]}" = "$1" ] && { echo "${args[i + 1]}"; return; }; done; }
case "$1" in
  version) echo 'version.BuildInfo{Version:"v4.fake"}' ;;
  package)
    dest="$(opt --destination)" ver="$(opt --version)" app="$(opt --app-version)" chart="$(basename "$2")"
    printf 'version: %s\nappVersion: "%s"\n' "$ver" "$app" >"$dest/$chart-$ver.tgz"
    ;;
  push)
    [ "${FAKE_PUSH_FAIL:-}" = 1 ] && { echo "push failed" >&2; exit 1; }
    f="$(basename "$2")"
    name="${f%%-[0-9]*}"
    ver="${f#"$name"-}"
    ver="${ver%.tgz}"
    mkdir -p "$FAKE_REG/$name"
    cp "$2" "$FAKE_REG/$name/${ver//+/_}"
    echo "Pushed: $3/$name:${ver//+/_}"
    ;;
  pull)
    name="$(basename "$2")"
    if [ "${FAKE_ABSENT_OK:-}" = 1 ] && [ "$name" = robotelos-absent ]; then exit 0; fi
    ver="$(opt --version)" dest="$(opt --destination)"
    src="$FAKE_REG/$name/${ver//+/_}"
    [ -f "$src" ] || { echo "Error: $name:$ver: not found" >&2; exit 1; }
    cp "$src" "$dest/$name-$ver.tgz"
    ;;
  show)
    cat "$3"
    ;;
  template)
    app="$(sed -n 's/^appVersion: "\(.*\)"$/\1/p' "$3")"
    tag="${app//+/-}"
    [ -n "${FAKE_BAD_TAG:-}" ] && tag="$FAKE_BAD_TAG"
    printf '        - image: "ghcr.io/robotelos/robotelos-x:%s"\n        - image: "postgres:17"\n' "$tag"
    ;;
esac
exit 0
FAKE
cat >"$fakebin/curl" <<'FAKE'
#!/usr/bin/env bash
echo "curl $*" >>"$FAKE_LOG"
url="${*: -1}"
name="${url#*/v2/charts/}"
name="${name%/tags/list}"
if [ ! -d "$FAKE_REG/$name" ]; then
  [ "${FAKE_CURL_STRICT:-}" = 1 ] && exit 22
  echo '{"errors":[{"code":"NAME_UNKNOWN"}]}'
  exit 0
fi
tags="$(ls "$FAKE_REG/$name" | sed 's/.*/"&"/' | paste -sd, -)"
[ "${FAKE_PLUS_TAG:-}" = 1 ] && tags="\"0.0.0-dev.17+31af28a\""
printf '{"name":"charts/%s","tags":[%s]}\n' "$name" "$tags"
FAKE
chmod +x "$fakebin/helm" "$fakebin/curl"

ver="0.0.0-dev.17+31af28a"
run_rc() { # variables V, APP, and any FAKE_* in the environment
  rm -rf "$FAKE_REG" "$work/out"
  mkdir -p "$work/out"
  : >"$FAKE_LOG"
  out="$(env PATH="$fakebin:$PATH" VERSION="$V" APP_VERSION="${APP-}" REGISTRY=reg.test:5000 CHARTS_OUT="$work/out" bash "$script" 2>&1)"
  code=$?
}

V="$ver" run_rc
check "round trip succeeds" 0 "$code" "$out" "ok"
for c in robotelos-control robotelos-data; do
  grep -q "^helm package .*deploy/helm/$c --version $ver --app-version $ver" "$FAKE_LOG" && pass "$c packaged with --version and --app-version" || bad "calls: $(cat "$FAKE_LOG")"
  grep -q "^helm push .*$c-$ver.tgz oci://reg.test:5000/charts --plain-http" "$FAKE_LOG" && pass "$c pushed" || bad "calls: $(cat "$FAKE_LOG")"
  grep -q "^helm pull oci://reg.test:5000/charts/$c --version $ver .*--plain-http" "$FAKE_LOG" && pass "$c pulled with the + version" || bad "calls: $(cat "$FAKE_LOG")"
done
grep -q "robotelos-absent" "$FAKE_LOG" && pass "an absent chart is pulled and must fail" || bad "no absent-chart pull"

V="$ver" APP="0.0.0-dev.99+deadbee" run_rc
check "appVersion differing from the version fails" 1 "$code" "$out" "robotelos-control"
[[ "$out" == *appVersion* ]] && pass "message names appVersion" || bad "output: $out"

V="$ver" FAKE_BAD_TAG="0.0.0-dev" run_rc
check "wrong image tag fails" 1 "$code" "$out" "image"

V="$ver" FAKE_PUSH_FAIL=1 run_rc
check "push failure fails" 1 "$code" "$out" "push"

V="$ver" FAKE_PLUS_TAG=1 run_rc
check "registry tag without _ fails" 1 "$code" "$out" "_"

V="$ver" FAKE_CURL_STRICT=1 run_rc
check "round trip succeeds with a strict curl" 0 "$code" "$out"

V="$ver" FAKE_ABSENT_OK=1 run_rc
check "a pull of the absent chart that succeeds fails the check" 1 "$code" "$out" "never pushed"

V="0.1.0" run_rc
check "a version without + is refused" 1 "$code" "$out" "+"
V="1.0.0+abc" run_rc
check "a version without pre-release is refused" 1 "$code" "$out" "pre-release"
V="" run_rc
check "no version is refused" 1 "$code" "$out" "VERSION"

[ "$fail" = 0 ] && echo "all ok" || exit 1
