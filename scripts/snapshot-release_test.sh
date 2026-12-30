#!/usr/bin/env bash
# SPDX-FileCopyrightText: 2026 Robotelos contributors
# SPDX-License-Identifier: Apache-2.0

# Test of scripts/snapshot-release.sh with a fake `gh` on PATH. The fake keeps the releases and tags of a pretend
# repository as files, records every call (one file per call, one argument per line) and answers like gh: "release not
# found" for an absent release, "HTTP 404" for an absent ref. FAKE_MAIN lists the commits of main, oldest first; FAKE_SIDE
# lists known commits that are not on main. Compare answers from the two lists, and 404 for any other commit. The answer
# shapes of compare and commits are written from the GitHub documentation, not recorded. Nothing reaches GitHub. Run:
# make release-scripts-test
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
  echo "${FAKE_GH_FAIL_MSG:-HTTP 502: Bad Gateway}" >&2
  exit 1
fi
# index COMMIT: the position of COMMIT on main, 0 for a known commit beside main, nothing for an unknown one.
index() {
  local c i=0
  for c in $FAKE_MAIN; do
    i=$((i + 1))
    [ "$c" = "$1" ] && { echo "$i"; return; }
  done
  [[ " $FAKE_SIDE " == *" $1 "* ]] && echo 0
}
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
    if has --cleanup-tag "$@"; then
      # Like gh: the release goes first; a missing tag then fails the command.
      [ -e "$FAKE_STATE/tags/$3" ] || { echo "failed to delete tag \"$3\": HTTP 404: Reference does not exist" >&2; exit 1; }
      rm -f "$FAKE_STATE/tags/$3"
    fi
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
    head="${FAKE_MAIN##* }"
    case "$2" in
      */commits/tags/*)
        [ -e "$FAKE_STATE/tags/${2##*/tags/}" ] || { echo "gh: No commit found for SHA (HTTP 422)" >&2; exit 1; }
        cat "$FAKE_STATE/tags/${2##*/tags/}"
        exit 0
        ;;
      */compare/*...*)
        range="${2##*/compare/}"
        base="${range%%...*}" to="${range##*...}"
        # FAKE_STATUS_FOR names a range whose answer is forced to FAKE_STATUS (an unknown status, for example).
        [ -n "${FAKE_STATUS_FOR:-}" ] && [ "$range" = "$FAKE_STATUS_FOR" ] && { echo "$FAKE_STATUS"; exit 0; }
        [ "$to" = main ] && to="$head"
        b="$(index "$base")" t="$(index "$to")"
        if [ -z "$b" ] || [ -z "$t" ]; then
          echo "gh: Not Found (HTTP 404)" >&2
          exit 1
        fi
        if [ "$base" = "$to" ]; then
          echo identical
        elif [ "$b" = 0 ] || [ "$t" = 0 ]; then
          echo diverged
        elif [ "$t" -gt "$b" ]; then
          echo ahead
        else
          echo behind
        fi
        exit 0
        ;;
    esac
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
other="0000000def0123456789abcdef0123456789abcd" # on main, older than $sha
newer="fffffffdef0123456789abcdef0123456789abcd" # on main, newer than $sha
side="5555555def0123456789abcdef0123456789abcd"  # known, not on main
unknown="9999999def0123456789abcdef0123456789abcd"
head_is_sha="$other $sha"
head_moved="$other $sha $newer"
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

# published_at COMMIT: a repository whose rolling release and tag are at COMMIT.
published_at() {
  reset_state snapshot
  echo "$1" >"$FAKE_STATE/tags/snapshot"
  echo "$1" >"$FAKE_STATE/releases/snapshot"
}

# run_rel: the environment comes from V, TS, EV, AD, R, S, MAIN (defaults: a clean snapshot of a push of the head of
# main). FAIL_ON makes the gh calls that contain it fail with FAIL_MSG (default HTTP 502).
run_rel() {
  local -a ghout=()
  [ -z "${GO:-}" ] || ghout=(GITHUB_OUTPUT="$GO")
  out="$(env -i "${ghout[@]}" PATH="$fakebin:$PATH" HOME="$HOME" FAKE_STATE="$FAKE_STATE" FAKE_CALLS="$FAKE_CALLS" \
    FAKE_GH_FAIL_ON="${FAIL_ON:-}" FAKE_GH_FAIL_MSG="${FAIL_MSG:-}" FAKE_STATUS_FOR="${STATUS_FOR:-}" FAKE_STATUS="${STATUS:-}" \
    FAKE_MAIN="${MAIN-$head_is_sha}" FAKE_SIDE="$side" GH_TOKEN=not-a-token REPO="${R-$repo}" VERSION="${V-$snap}" SHA="${S-$sha}" \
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
state() { (cd "$FAKE_STATE" && grep -r . . 2>/dev/null | sort); }
# assert_untouched NAME BEFORE: no create and no delete was called, and the releases and tags are still BEFORE.
assert_untouched() {
  if ! grep -qxE 'create|delete|DELETE' "$FAKE_CALLS"/* 2>/dev/null && [ "$(state)" = "$2" ]; then
    pass "$1: nothing deleted or created"
  else
    bad "$1: something was deleted or created: $(dump)"
  fi
}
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
EV=push MAIN="$head_moved" GO="$gout" run_rel
published_is "output, no release yet and SHA is not the head" false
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

# --- The rolling release moves forward only: the published commit decides, not the head of main (issue #1137) ---
# run_case: run_rel with a fresh GITHUB_OUTPUT; $before is the state before the run.
run_case() {
  rm -f "$gout"
  before="$(state)"
  GO="$gout" run_rel
}
# assert_rolling_replaced NAME: the rolling release was deleted, then created at $sha.
assert_rolling_replaced() {
  check "$1: succeeds" 0 "$code" "$out"
  [ "$(nof delete snapshot)" = 1 ] && [ "$(nof create snapshot)" = 1 ] && [ "$(cat "$FAKE_STATE/tags/snapshot")" = "$sha" ] &&
    pass "$1: snapshot is replaced, now at the commit" || bad "$1: snapshot is not replaced: $(dump) $out"
  published_is "$1" true
}

published_at "$other"
EV=push MAIN="$head_moved" run_case
assert_rolling_replaced "push, newer than published, the head has moved"

published_at "$sha"
EV=push MAIN="$head_moved" run_case
assert_rolling_replaced "push, the published commit again, the head has moved"

published_at "$newer"
EV=push MAIN="$head_moved" run_case
check "push, older than published: exit 0" 0 "$code" "$out" "older than the published"
assert_untouched "push, older than published" "$before"
published_is "push, older than published" false

published_at "$side"
EV=push run_case
check "push, published commit diverged: exit 0 with a warning" 0 "$code" "$out" "::warning::"
assert_untouched "push, published commit diverged" "$before"
published_is "push, published commit diverged" false

for ev in push schedule; do
  published_at "$other"
  EV="$ev" S="$side" run_case
  check "$ev, SHA not on main: exit 0" 0 "$code" "$out" "not on main"
  assert_untouched "$ev, SHA not on main" "$before"
  published_is "$ev, SHA not on main" false
done

# --- Without both the release and its tag there is no published commit: only the head of main is published ---
reset_state
EV=push MAIN="$head_moved" run_case
check "neither release nor tag, SHA is not the head: exit 0" 0 "$code" "$out" "head of main"
assert_untouched "neither release nor tag, SHA is not the head" "$before"

reset_state
echo "$other" >"$FAKE_STATE/tags/snapshot"
EV=push MAIN="$head_moved" run_case
check "orphan tag, SHA is not the head: exit 0" 0 "$code" "$out" "head of main"
assert_untouched "orphan tag, SHA is not the head" "$before"
published_is "orphan tag, SHA is not the head" false

published_at "$other"
rm "$FAKE_STATE/tags/snapshot"
EV=push MAIN="$head_moved" run_case
check "release without tag, SHA is not the head: exit 0" 0 "$code" "$out" "head of main"
assert_untouched "release without tag, SHA is not the head" "$before"
published_is "release without tag, SHA is not the head" false

published_at "$other"
rm "$FAKE_STATE/tags/snapshot"
EV=push run_case
assert_rolling_replaced "release without tag, SHA is the head"

# --- The nightly run creates its dated release also when the rolling one is skipped; published stays false ---
# schedule_dated_only NAME: only the dated release is created, and the rolling one is as before.
schedule_dated_only() {
  local rolling
  rolling="$(state | grep '/snapshot:')"
  EV=schedule MAIN="$head_moved" run_case
  check "$1: succeeds" 0 "$code" "$out"
  assert_create "$dated" "$1"
  [ "$(cat "$FAKE_STATE/tags/$dated" 2>/dev/null)" = "$sha" ] && pass "$1: the dated tag is at the commit" || bad "$1: dated tag: $(dump)"
  [ "$(nof create snapshot)" = 0 ] && ! grep -qxE 'delete|DELETE' "$FAKE_CALLS"/* && [ "$(state | grep '/snapshot:')" = "$rolling" ] &&
    pass "$1: the rolling release is untouched" || bad "$1: rolling: $(dump)"
  published_is "$1" false
}
published_at "$newer"
schedule_dated_only "schedule, older than published"
before="$(state)"
rm -f "${FAKE_CALLS:?}"/*
EV=schedule MAIN="$head_moved" run_case
check "schedule, older than published, again: succeeds" 0 "$code" "$out"
assert_untouched "schedule, older than published, again" "$before"
published_at "$side"
schedule_dated_only "schedule, published commit diverged"
reset_state
schedule_dated_only "schedule, no release yet and SHA is not the head"

published_at "$other"
EV=schedule MAIN="$head_moved" run_case
assert_rolling_replaced "schedule, newer than published, the head has moved"
[ "$(nof create "$dated")" = 1 ] && pass "schedule, newer than published: the dated release is created" || bad "schedule, newer than published: $(dump)"

# --- Every read comes before the first delete; a failing read is an error, never "absent" ---
# read_fails NAME FAIL_ON MESSAGE
read_fails() {
  published_at "$other"
  EV=schedule FAIL_ON="$2" FAIL_MSG="$3" run_case
  check "$1 fails with $3: refused" 1 "$code" "$out" "$3"
  assert_untouched "$1 fails with $3" "$before"
}
for msg in "HTTP 502: Bad Gateway" "gh: Not Found (HTTP 404)"; do
  read_fails "compare of SHA with main" "compare/$sha...main" "$msg"
  read_fails "read of the published commit" "commits/tags/snapshot" "$msg"
  read_fails "compare with the published commit" "compare/$other...$sha" "$msg"
  read_fails "read of the dated release" "release view $dated" "$msg"
  read_fails "read of the rolling release" "release view snapshot" "$msg"
done
read_fails "read of the rolling tag" "git/ref/tags/snapshot" "HTTP 502: Bad Gateway"

published_at "$other"
EV=push S="$unknown" run_case
check "SHA unknown to GitHub: refused" 1 "$code" "$out" "HTTP 404"
assert_untouched "SHA unknown to GitHub" "$before"

# --- An answer that is no known status or no commit is refused ---
published_at "not-a-commit"
EV=push run_case
check "published commit is not a hash: refused" 1 "$code" "$out" "not a commit"
assert_untouched "published commit is not a hash" "$before"

published_at "$other"
EV=push STATUS_FOR="$other...$sha" STATUS=rebased run_case
check "unknown compare status of published...SHA: refused" 1 "$code" "$out" "unknown status 'rebased'"
assert_untouched "unknown compare status of published...SHA" "$before"

grep -q not-a-token "$work/all.out" && bad "the token appears in an output" || pass "the token is never printed"
exit "$fail"
