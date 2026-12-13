#!/usr/bin/env bash
# SPDX-FileCopyrightText: 2026 Robotelos contributors
# SPDX-License-Identifier: Apache-2.0

# Test of scripts/snapshot-release.sh with a fake `gh` on PATH. The fake keeps the releases and tags of a pretend
# repository as files, records every call (one file per call, one argument per line) and answers like gh: "release not
# found" for an absent release, "HTTP 404" for an absent ref. Nothing reaches GitHub. Run: make release-scripts-test
set -uo pipefail
here="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
# shellcheck source=scripts/release-test-lib.sh
source "$here/release-test-lib.sh"
work="$(mktemp -d)"
trap 'rm -rf "$work"' EXIT

script="$here/snapshot-release.sh"
fakebin="$work/fakebin"
mkdir -p "$fakebin"
export FAKE_STATE="$work/state" FAKE_CALLS="$work/calls"
cat >"$fakebin/gh" <<'FAKE'
#!/usr/bin/env bash
n=$(($(find "$FAKE_CALLS" -type f | wc -l) + 1))
printf '%s\n' "$@" >"$FAKE_CALLS/$(printf '%03d' "$n")"
if [ -n "${FAKE_GH_FAIL_ON:-}" ] && [[ "$*" == *"$FAKE_GH_FAIL_ON"* ]]; then
  echo "HTTP 502: Bad Gateway" >&2
  exit 1
fi
has() {
  local want="$1" a
  shift
  for a in "$@"; do [ "$a" = "$want" ] && return 0; done
  return 1
}
target() {
  while [ $# -gt 0 ]; do
    [ "$1" = --target ] && { printf '%s' "$2"; return; }
    shift
  done
}
case "$1 $2" in
  "release view")
    [ -e "$FAKE_STATE/releases/$3" ] || { echo "release not found" >&2; exit 1; }
    echo "$3"
    ;;
  "release delete")
    [ -e "$FAKE_STATE/releases/$3" ] || { echo "release not found" >&2; exit 1; }
    rm -f "$FAKE_STATE/releases/$3"
    if has --cleanup-tag "$@"; then rm -f "$FAKE_STATE/tags/$3"; fi
    ;;
  "release create")
    if [ -e "$FAKE_STATE/releases/$3" ]; then
      echo "a release with the same tag name already exists: $3" >&2
      exit 1
    fi
    [ -e "$FAKE_STATE/tags/$3" ] || target "$@" >"$FAKE_STATE/tags/$3"
    cp "$FAKE_STATE/tags/$3" "$FAKE_STATE/releases/$3"
    ;;
  api*)
    if [[ "$*" == *"/commits/main"* ]]; then
      echo "$FAKE_HEAD"
      exit 0
    fi
    path="${!#}"
    tag="${path##*/tags/}"
    if has DELETE "$@"; then
      [ -e "$FAKE_STATE/tags/$tag" ] || { echo "gh: Not Found (HTTP 404)" >&2; exit 1; }
      rm -f "$FAKE_STATE/tags/$tag"
    else
      [ -e "$FAKE_STATE/tags/$tag" ] || { echo "gh: Not Found (HTTP 404)" >&2; exit 1; }
      printf '{"ref":"refs/tags/%s"}\n' "$tag"
    fi
    ;;
  *)
    echo "fake gh: unexpected call: $*" >&2
    exit 2
    ;;
esac
exit 0
FAKE
chmod +x "$fakebin/gh"

repo="robotelos/robotelos"
sha="abc1234def0123456789abcdef0123456789abcd"
other="0000000def0123456789abcdef0123456789abcd"
snap="0.1.1-dev.12+abc1234"
dated="0.1.1-dev.12-abc1234"

assets="$work/dist"
mkdir -p "$assets"
for f in "robotelos_${snap}_linux_amd64.tar.gz" "robotelos-server_${snap}_linux_arm64.tar.gz" \
  "robotelos-load_${snap}_windows_amd64.zip" "robotelos_${snap}_windows_amd64.zip" checksums.txt checksums.txt.sigstore.json \
  "robotelos_${snap}_linux_amd64.tar.gz.sbom.json" artifacts.json metadata.json install.sh; do
  echo "$f" >"$assets/$f"
done
want_assets="$(printf '%s\n' "$assets/robotelos_${snap}_linux_amd64.tar.gz" "$assets/robotelos-server_${snap}_linux_arm64.tar.gz" \
  "$assets/robotelos-load_${snap}_windows_amd64.zip" "$assets/robotelos_${snap}_windows_amd64.zip" \
  "$assets/checksums.txt" "$assets/checksums.txt.sigstore.json" | sort)"

# reset_state [RELEASE...]: an empty pretend repository, then each named release and its tag at commit $other.
reset_state() {
  rm -rf "$FAKE_STATE" "$FAKE_CALLS"
  mkdir -p "$FAKE_STATE/releases" "$FAKE_STATE/tags" "$FAKE_CALLS"
  local r
  for r in "$@"; do
    echo "$other" >"$FAKE_STATE/tags/$r"
    echo "$other" >"$FAKE_STATE/releases/$r"
  done
}

# run_rel: the environment comes from V, TS, EV, AD, R, S (defaults: a clean snapshot of a push).
run_rel() {
  local -a ghout=()
  [ -z "${GO:-}" ] || ghout=(GITHUB_OUTPUT="$GO")
  out="$(env -i "${ghout[@]}" PATH="$fakebin:$PATH" HOME="$HOME" FAKE_STATE="$FAKE_STATE" FAKE_CALLS="$FAKE_CALLS" \
    FAKE_GH_FAIL_ON="${FAIL_ON:-}" FAKE_HEAD="${HEAD_SHA-$sha}" GH_TOKEN=not-a-token REPO="${R-$repo}" VERSION="${V-$snap}" SHA="${S-$sha}" \
    TREE_STATE="${TS-clean}" EVENT="${EV-push}" ASSET_DIR="${AD-$assets}" bash "$script" 2>&1)"
  code=$?
  printf '%s\n' "$out" >>"$work/all.out"
}
ncalls() { find "$FAKE_CALLS" -type f | wc -l | tr -d ' '; }
# calls_of VERB TAG: the files of the calls `gh release VERB TAG`, in order.
calls_of() {
  local f
  for f in "$FAKE_CALLS"/*; do
    [ -e "$f" ] || continue
    [ "$(sed -n 1p "$f")" = release ] && [ "$(sed -n 2p "$f")" = "$1" ] && [ "$(sed -n 3p "$f")" = "$2" ] && echo "$f"
  done
}
nof() { calls_of "$1" "$2" | grep -c . | tr -d ' '; }
# arg_after FILE FLAG: the argument that follows FLAG in a call file.
arg_after() { grep -A1 -x -- "$2" "$1" | sed -n 2p; }
releases() { find "$FAKE_STATE/releases" -type f -printf '%f\n' | sort | tr '\n' ' '; }
dump() { for f in "$FAKE_CALLS"/*; do [ -e "$f" ] && echo "[$(tr '\n' ' ' <"$f")]"; done; }
# assert_create TAG NAME: the create call of TAG has the flags of a pre-release on $sha, the notes and the assets.
assert_create() {
  local tag="$1" name="$2" f notes
  f="$(calls_of create "$tag" | tail -1)"
  [ -n "$f" ] || { bad "$name: no create of $tag: $(dump)"; return; }
  grep -qx -- --prerelease "$f" && pass "$name: $tag is a pre-release" || bad "$name: no --prerelease: $(dump)"
  grep -qx -- --latest=false "$f" && pass "$name: $tag is not latest" || bad "$name: no --latest=false: $(dump)"
  [ "$(arg_after "$f" --target)" = "$sha" ] && pass "$name: $tag targets the commit" || bad "$name: target: $(dump)"
  [ "$(arg_after "$f" --repo)" = "$repo" ] && pass "$name: $tag in REPO" || bad "$name: repo: $(dump)"
  notes="$(arg_after "$f" --notes)"
  [[ "$notes" == *"$snap"* && "$notes" == *"$sha"* ]] && pass "$name: $tag notes name the version and the commit" || bad "$name: notes: '$notes'"
  [ "$(grep -x -- "$assets/.*" "$f" | sort)" = "$want_assets" ] && pass "$name: $tag assets are exactly the archives, checksums.txt and its bundle" ||
    bad "$name: assets: $(grep -- "$assets/" "$f")"
}
# assert_no_forbidden_tag NAME: no call names a tag or ref that starts with v, latest or main.
assert_no_forbidden_tag() {
  local f bad_hit=""
  for f in "$FAKE_CALLS"/*; do
    [ -e "$f" ] || continue
    if [ "$(sed -n 1p "$f")" = release ] && [[ "$(sed -n 3p "$f")" =~ ^(v|latest|main) ]]; then bad_hit="$f"; fi
    grep -qE '(^|/)tags/(v|latest|main)' "$f" && bad_hit="$f"
  done
  [ -z "$bad_hit" ] && pass "$1: no tag starting with v, latest or main is touched" || bad "$1: forbidden tag: $(dump)"
}

# --- Push, no release yet: creates only the rolling release ---
reset_state
EV=push run_rel
check "push, absent: succeeds" 0 "$code" "$out"
assert_create snapshot "push, absent"
[ "$(nof create "$dated")" = 0 ] && pass "push, absent: no dated release" || bad "push created a dated release: $(dump)"
[ "$(releases)" = "snapshot " ] && [ "$(cat "$FAKE_STATE/tags/snapshot")" = "$sha" ] && pass "push, absent: exactly the release snapshot at the commit" ||
  bad "push, absent: releases $(releases)"
assert_no_forbidden_tag "push, absent"

# --- Push, release exists on another commit: deleted with its tag, then created ---
reset_state snapshot
EV=push run_rel
check "push, exists: succeeds" 0 "$code" "$out"
d="$(calls_of delete snapshot)"
c="$(calls_of create snapshot)"
[ -n "$d" ] && grep -qx -- --cleanup-tag "$d" && grep -qx -- --yes "$d" && pass "push, exists: deleted with --cleanup-tag" || bad "push, exists: delete: $(dump)"
[ -n "$d" ] && [ -n "$c" ] && [[ "$d" < "$c" ]] && pass "push, exists: delete before create" || bad "push, exists: order: $(dump)"
assert_create snapshot "push, exists"
[ "$(releases)" = "snapshot " ] && [ "$(cat "$FAKE_STATE/tags/snapshot")" = "$sha" ] && pass "push, exists: replaced, now at the commit" || bad "push, exists: $(releases)"

# --- The same commit twice: still exactly one release snapshot at the commit ---
reset_state
EV=push run_rel
first="$code"
EV=push run_rel
[ "$first" = 0 ] && [ "$code" = 0 ] && pass "same commit twice: both succeed" || bad "same commit twice: codes $first $code: $out"
[ "$(releases)" = "snapshot " ] && [ "$(cat "$FAKE_STATE/tags/snapshot")" = "$sha" ] && pass "same commit twice: exactly one release snapshot at the commit" ||
  bad "same commit twice: $(releases)"

# --- An orphan tag snapshot (an earlier delete removed the release, not the tag): the tag is removed before create ---
reset_state
echo "$other" >"$FAKE_STATE/tags/snapshot"
EV=push run_rel
check "orphan tag: succeeds" 0 "$code" "$out"
[ "$(cat "$FAKE_STATE/tags/snapshot" 2>/dev/null)" = "$sha" ] && pass "orphan tag: the new release sits on the commit, not the old tag" || bad "orphan tag: $(dump)"

# --- Schedule: the rolling and the dated release, the dated one once ---
reset_state
EV=schedule run_rel
check "schedule, first: succeeds" 0 "$code" "$out"
assert_create snapshot "schedule, first"
assert_create "$dated" "schedule, first"
[[ "$dated" != *+* ]] && [ "$(releases)" = "$(printf '%s\n' "$dated" snapshot | sort | tr '\n' ' ')" ] && pass "schedule, first: snapshot and $dated" || bad "schedule, first: $(releases)"
assert_no_forbidden_tag "schedule, first"
EV=schedule run_rel
check "schedule, second: succeeds" 0 "$code" "$out"
[ "$(nof create "$dated")" = 1 ] && [ "$(nof delete "$dated")" = 0 ] && pass "schedule, second: the dated release is not created or deleted again" || bad "schedule, second: $(dump)"
[ "$(releases)" = "$(printf '%s\n' "$dated" snapshot | sort | tr '\n' ' ')" ] && pass "schedule, second: still one dated release" || bad "schedule, second: $(releases)"

# --- Events that publish nothing ---
for ev in workflow_dispatch pull_request; do
  reset_state
  EV="$ev" run_rel
  check "$ev: exit 0" 0 "$code" "$out"
  [ "$(ncalls)" = 0 ] && pass "$ev: no gh call" || bad "$ev: calls: $(dump)"
done
reset_state
EV=release run_rel
check "unknown event refused" 1 "$code" "$out" "EVENT"
[ "$(ncalls)" = 0 ] && pass "unknown event: no gh call" || bad "unknown event: $(dump)"

# --- Not a snapshot: a tagged head or a dirty tree ---
for ev in push schedule; do
  reset_state
  EV="$ev" V=0.1.0 run_rel
  check "$ev, tagged head: exit 0" 0 "$code" "$out"
  [ "$(ncalls)" = 0 ] && pass "$ev, tagged head: no gh call" || bad "$ev, tagged head: $(dump)"
  reset_state
  EV="$ev" TS=dirty run_rel
  check "$ev, dirty tree: exit 0" 0 "$code" "$out"
  [ "$(ncalls)" = 0 ] && pass "$ev, dirty tree: no gh call" || bad "$ev, dirty tree: $(dump)"
done

# --- A computed tag that starts with v, latest or main is refused before any gh call ---
for v in "v0.1.1-dev.12+abc1234" "latest+abc1234" "main-1+abc1234"; do
  for ev in push schedule; do
    reset_state
    EV="$ev" V="$v" run_rel
    check "$ev, VERSION $v: refused" 1 "$code" "$out" "refusing"
    [ "$(ncalls)" = 0 ] && pass "$ev, VERSION $v: no gh call" || bad "$ev, VERSION $v: $(dump)"
  done
done

# --- Missing inputs ---
for f in checksums.txt checksums.txt.sigstore.json; do
  reset_state
  mkdir -p "$work/partial"
  rm -f "$work/partial"/*
  cp "$assets"/* "$work/partial/"
  rm "$work/partial/$f"
  EV=push AD="$work/partial" run_rel
  check "missing $f: refused" 1 "$code" "$out" "$f"
  [ "$(ncalls)" = 0 ] && pass "missing $f: no gh call" || bad "missing $f: $(dump)"
done
reset_state
rm -f "$work/partial"/*
cp "$assets/checksums.txt" "$assets/checksums.txt.sigstore.json" "$work/partial/"
EV=push AD="$work/partial" run_rel
check "no archive: refused" 1 "$code" "$out" "no archive"
reset_state
EV=push R="" run_rel
check "empty REPO: refused" 1 "$code" "$out" "REPO"
reset_state
EV=push S="abc1234" run_rel
check "short SHA: refused" 1 "$code" "$out" "SHA"
[ "$(ncalls)" = 0 ] && pass "short SHA: no gh call" || bad "short SHA: $(dump)"

# --- An error other than "not found" is not taken for an absent release ---
reset_state snapshot
EV=push FAIL_ON="release view" run_rel
check "view fails with HTTP 502: refused" 1 "$code" "$out"
[ "$(nof create snapshot)" = 0 ] && [ "$(nof delete snapshot)" = 0 ] && pass "view fails: nothing deleted or created" || bad "view fails: $(dump)"

# --- An error other than HTTP 404 while reading the tag snapshot fails before any delete or create ---
reset_state
EV=push FAIL_ON="git/ref/tags/snapshot" run_rel
check "tag read fails with HTTP 502: refused" 1 "$code" "$out"
[ "$(nof create snapshot)" = 0 ] && [ "$(nof delete snapshot)" = 0 ] && ! grep -qx DELETE "$FAKE_CALLS"/* 2>/dev/null && pass "tag read fails: nothing deleted or created" || bad "tag read fails: $(dump)"

# --- A re-run of an old run: SHA is no longer the head of main, so nothing is touched ---
for ev in push schedule; do
  reset_state snapshot
  EV="$ev" HEAD_SHA="$other" run_rel
  check "$ev, SHA is not the head of main: exit 0" 0 "$code" "$out" "head of main"
  [ "$(nof create snapshot)" = 0 ] && [ "$(nof delete snapshot)" = 0 ] && [ "$(nof create "$dated")" = 0 ] && pass "$ev, old SHA: no create, no delete" || bad "$ev, old SHA: $(dump)"
  [ "$(cat "$FAKE_STATE/releases/snapshot")" = "$other" ] && pass "$ev, old SHA: the release snapshot is untouched" || bad "$ev, old SHA: $(releases)"
done
reset_state
EV=push FAIL_ON="commits/main" run_rel
check "reading the head of main fails: refused" 1 "$code" "$out"
[ "$(ncalls)" = 1 ] && pass "head read fails: no other gh call" || bad "head read fails: $(dump)"

# --- The output published=true|false in the file GITHUB_OUTPUT names (the job verify-release runs only on true) ---
gout="$work/github_output"
# published_is NAME WANT: the file holds exactly one line published=WANT.
published_is() {
  [ "$(cat "$gout" 2>/dev/null)" = "published=$2" ] && pass "$1: published=$2" || bad "$1: GITHUB_OUTPUT holds '$(cat "$gout" 2>/dev/null)', want published=$2"
}
reset_state
rm -f "$gout"
EV=push GO="$gout" run_rel
check "output, push of the head: succeeds" 0 "$code" "$out"
published_is "output, push of the head" true
reset_state
rm -f "$gout"
EV=schedule GO="$gout" run_rel
published_is "output, schedule of the head" true
reset_state
rm -f "$gout"
EV=push HEAD_SHA="$other" GO="$gout" run_rel
published_is "output, old SHA" false
for ev in workflow_dispatch pull_request; do
  rm -f "$gout"
  EV="$ev" GO="$gout" run_rel
  published_is "output, $ev" false
done
rm -f "$gout"
EV=push V=0.1.0 GO="$gout" run_rel
published_is "output, tagged head" false
rm -f "$gout"
EV=push TS=dirty GO="$gout" run_rel
published_is "output, dirty tree" false
reset_state
rm -f "$gout"
EV=push run_rel
check "output unset: succeeds" 0 "$code" "$out"
[ ! -e "$gout" ] && ! grep -q 'published=' "$work/all.out" && pass "output unset: nothing written" || bad "output unset: a file or line was written"

grep -q not-a-token "$work/all.out" && bad "the token appears in an output" || pass "the token is never printed"
exit "$fail"
