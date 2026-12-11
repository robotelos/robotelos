#!/usr/bin/env bash
# SPDX-FileCopyrightText: 2026 Robotelos contributors
# SPDX-License-Identifier: Apache-2.0

# Test of scripts/snapshot-release-verify.sh with a fake `curl` on PATH that serves the files of a local directory as
# the assets of the release `snapshot` and logs every call. Nothing reaches GitHub. Run: make release-scripts-test
set -uo pipefail
here="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
# shellcheck source=scripts/release-test-lib.sh
source "$here/release-test-lib.sh"
work="$(mktemp -d)"
trap 'rm -rf "$work"' EXIT

script="$here/snapshot-release-verify.sh"
fakebin="$work/fakebin"
mkdir -p "$fakebin"
export FAKE_LOG="$work/curl.log" FAKE_SRC="$work/served"
cat >"$fakebin/curl" <<'FAKE'
#!/usr/bin/env bash
echo "curl $*" >>"$FAKE_LOG"
out="" url=""
while [ $# -gt 0 ]; do
  case "$1" in
    -o) out="$2"; shift ;;
    -*) ;;
    *) url="$1" ;;
  esac
  shift
done
prefix="https://github.com/robotelos/robotelos/releases/download/snapshot/"
[[ "$url" == "$prefix"* ]] || { echo "curl: (6) unexpected URL $url" >&2; exit 6; }
name="${url#"$prefix"}"
name="${name//%2B/+}"
[ -f "$FAKE_SRC/$name" ] || { echo "curl: (22) The requested URL returned error: 404" >&2; exit 22; }
cp "$FAKE_SRC/$name" "$out"
FAKE
chmod +x "$fakebin/curl"

snap="0.1.1-dev.12+abc1234"
archives=("robotelos_${snap}_linux_amd64.tar.gz" "robotelos-server_${snap}_linux_arm64.tar.gz" "robotelos-load_${snap}_windows_amd64.zip")
sum() { if command -v sha256sum >/dev/null 2>&1; then sha256sum "$1" | cut -d' ' -f1; else shasum -a 256 "$1" | cut -d' ' -f1; fi; }

# serve: the release as published: the archives, checksums.txt (which also lists an SBOM and an installer that are not
# attached) and the bundle.
serve() {
  rm -rf "$FAKE_SRC"
  mkdir -p "$FAKE_SRC"
  local a
  for a in "${archives[@]}"; do echo "content of $a" >"$FAKE_SRC/$a"; done
  echo "sbom" >"$work/sbom.json"
  echo "installer" >"$work/install.sh"
  {
    for a in "${archives[@]}"; do printf '%s  %s\n' "$(sum "$FAKE_SRC/$a")" "$a"; done
    printf '%s  %s\n' "$(sum "$work/sbom.json")" "robotelos_${snap}_linux_amd64.tar.gz.sbom.json"
    printf '%s  %s\n' "$(sum "$work/install.sh")" "install.sh"
  } >"$FAKE_SRC/checksums.txt"
  echo '{"bundle":true}' >"$FAKE_SRC/checksums.txt.sigstore.json"
}

run_verify() {
  : >"$FAKE_LOG"
  out="$(env -i PATH="$fakebin:$PATH" HOME="$HOME" FAKE_LOG="$FAKE_LOG" FAKE_SRC="$FAKE_SRC" GH_TOKEN=not-a-token GITHUB_TOKEN=not-a-token \
    REPO="${R-robotelos/robotelos}" VERSION="${V-}" bash "$script" 2>&1)"
  code=$?
}

# --- The published release verifies ---
serve
run_verify
check "good release: succeeds" 0 "$code" "$out"
for a in "${archives[@]}"; do
  enc="${a//+/%2B}"
  grep -q "https://github.com/robotelos/robotelos/releases/download/snapshot/$enc\$" "$FAKE_LOG" && pass "good release: downloads $a by its direct URL" || bad "no download of $a: $(cat "$FAKE_LOG")"
done
grep -q "/snapshot/checksums.txt\$" "$FAKE_LOG" && grep -q "/snapshot/checksums.txt.sigstore.json\$" "$FAKE_LOG" && pass "good release: downloads checksums.txt and its bundle" || bad "checksums: $(cat "$FAKE_LOG")"
[ "$(grep -c . "$FAKE_LOG")" = 5 ] && pass "good release: five downloads, the unattached SBOM and installer are not fetched" || bad "downloads: $(cat "$FAKE_LOG")"
grep -q 'api.github.com' "$FAKE_LOG" && bad "the API was called: $(cat "$FAKE_LOG")" || pass "good release: no api.github.com"
grep -qiE 'not-a-token|authorization|-H ' "$FAKE_LOG" && bad "a token or header was sent: $(cat "$FAKE_LOG")" || pass "good release: anonymous, no header, no token"
V="$snap" run_verify
check "good release with VERSION: succeeds" 0 "$code" "$out"

# --- A wrong VERSION: the archives are of another snapshot ---
V="0.1.1-dev.13+def5678" run_verify
check "other VERSION: refused" 1 "$code" "$out" "0.1.1-dev.13+def5678"

# --- A corrupted archive ---
serve
echo tampered >"$FAKE_SRC/${archives[1]}"
run_verify
check "corrupted archive: refused" 1 "$code" "$out" "${archives[1]}"

# --- A listed archive that is not attached ---
serve
rm "$FAKE_SRC/${archives[2]}"
run_verify
check "missing archive: refused" 1 "$code" "$out" "${archives[2]}"

# --- checksums.txt or its bundle missing ---
for f in checksums.txt checksums.txt.sigstore.json; do
  serve
  rm "$FAKE_SRC/$f"
  run_verify
  check "missing $f: refused" 1 "$code" "$out" "$f"
done

# --- checksums.txt without an archive line, or with an unsafe name ---
serve
grep -vE '\.(tar\.gz|zip)$' "$FAKE_SRC/checksums.txt" >"$work/c" && mv "$work/c" "$FAKE_SRC/checksums.txt"
run_verify
check "no archive listed: refused" 1 "$code" "$out" "no archive"
serve
printf '%s  %s\n' "$(sum "$FAKE_SRC/${archives[0]}")" "../evil.tar.gz" >>"$FAKE_SRC/checksums.txt"
run_verify
check "unsafe name: refused" 1 "$code" "$out" "evil"
grep -q 'evil' "$FAKE_LOG" && bad "the unsafe name was fetched: $(cat "$FAKE_LOG")" || pass "unsafe name: not fetched"

# --- Missing REPO ---
R="" run_verify
check "empty REPO: refused" 1 "$code" "$out" "REPO"

exit "$fail"
