#!/usr/bin/env bash
# SPDX-FileCopyrightText: 2026 Robotelos contributors
# SPDX-License-Identifier: Apache-2.0

# Test of scripts/release-env.sh in throwaway git repositories. Run: make release-scripts-test
set -uo pipefail
here="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
# shellcheck source=scripts/release-test-lib.sh
source "$here/release-test-lib.sh"
setup_work

script="$here/release-env.sh"

# run_env DIR ARGS...: the script run inside DIR; sets out, err and code.
run_env() {
  local dir="$1"
  shift
  out="$(cd "$dir" && bash "$script" "$@" 2>"$work/err")"
  code=$?
  err="$(cat "$work/err")"
}

# value NAME: the value of an export line of $out.
value() {
  local line
  while IFS= read -r line; do
    case "$line" in
      "export $1='"*)
        line="${line#"export $1='"}"
        printf '%s' "${line%\'}"
        return
        ;;
    esac
  done <<<"$out"
}

# A stable tag.
new_repo "$work/stable"
gitq -C "$work/stable" tag v0.1.0
sha="$(git -C "$work/stable" rev-parse HEAD)"
run_env "$work/stable" release 0.1.0
check "stable tag: exit code" 0 "$code" "$err"
[ "$(value VERSION)" = "0.1.0" ] && [ "$(value COMMIT)" = "$sha" ] && [ "$(value TREE_STATE)" = "clean" ] && [ "$(value IMAGE_TAG_1)" = "0.1.0" ] &&
  [ -z "$(value IMAGE_TAG_2)" ] && [ -z "$(value IMAGE_TAG_3)" ] && [ -z "$(value IMAGE_TAG_4)" ] &&
  [ "$(value GORELEASER_CURRENT_TAG)" = "v0.1.0" ] && [[ "$(value DATE)" == 20*Z ]] &&
  pass "stable tag: only the exact version tag (no sha, no X.Y, no latest)" || bad "stable tag: values: $out"
run_env "$work/stable" snapshot
check "snapshot on a stable tag: exit code" 0 "$code" "$err"
[ "$(value IMAGE_TAG_1)" = "0.1.0" ] && [ "$(value IMAGE_TAG_2)" = "0.1" ] && [ "$(value IMAGE_TAG_3)" = "latest" ] && [ "$(value IMAGE_TAG_4)" = "sha-${sha:0:7}" ] &&
  pass "snapshot maps by position" || bad "snapshot positions: $out"

# A release candidate tag.
new_repo "$work/rc"
gitq -C "$work/rc" tag -a -m rc v0.1.0-rc.1
sha="$(git -C "$work/rc" rev-parse HEAD)"
run_env "$work/rc" release 0.1.0-rc.1
check "rc tag: exit code" 0 "$code" "$err"
[ "$(value IMAGE_TAG_1)" = "0.1.0-rc.1" ] && [ -z "$(value IMAGE_TAG_2)" ] && [ -z "$(value IMAGE_TAG_3)" ] && [ -z "$(value IMAGE_TAG_4)" ] &&
  pass "rc tag: only the exact version tag" || bad "rc tag: values: $out"

# rc.1 (annotated) and 0.1.0 (lightweight) on one commit: each request gets its own version.
new_repo "$work/both"
gitq -C "$work/both" tag -a -m rc v0.1.0-rc.1
gitq -C "$work/both" tag v0.1.0
run_env "$work/both" release 0.1.0
[ "$code" = 0 ] && [ "$(value VERSION)" = "0.1.0" ] && [ "$(value IMAGE_TAG_1)" = "0.1.0" ] && pass "two tags on one commit: 0.1.0" || bad "two tags, 0.1.0: $code $out $err"
run_env "$work/both" release 0.1.0-rc.1
[ "$code" = 0 ] && [ "$(value VERSION)" = "0.1.0-rc.1" ] && [ "$(value IMAGE_TAG_1)" = "0.1.0-rc.1" ] && pass "two tags on one commit: 0.1.0-rc.1" || bad "two tags, rc.1: $code $out $err"

# The previous tag of the release notes (ADR 0037 decision 20): only a v* tag, never `snapshot` or a dated tag.
# The first release has no previous tag: GORELEASER_PREVIOUS_TAG is not exported.
run_env "$work/stable" release 0.1.0
[ "$code" = 0 ] && [[ "$out" != *GORELEASER_PREVIOUS_TAG* ]] && pass "first release: no GORELEASER_PREVIOUS_TAG" || bad "first release: $code $out $err"
# rc.1 and a dated tag on c0; a dated tag on c1; snapshot and v0.1.0 on c2 (HEAD). git describe without a match would
# give the dated tag of c1.
new_repo "$work/prev" 1
gitq -C "$work/prev" tag -a -m rc v0.1.0-rc.1
gitq -C "$work/prev" tag 0.0.0-dev.1-aaaaaaa
gitq -C "$work/prev" commit -q --allow-empty -m c1
gitq -C "$work/prev" tag 0.1.1-dev.12-abc1234
gitq -C "$work/prev" commit -q --allow-empty -m c2
gitq -C "$work/prev" tag snapshot
gitq -C "$work/prev" tag v0.1.0
run_env "$work/prev" release 0.1.0
[ "$code" = 0 ] && [ "$(value GORELEASER_PREVIOUS_TAG)" = "v0.1.0-rc.1" ] && pass "previous tag: v0.1.0-rc.1, not snapshot or a dated tag" ||
  bad "previous tag: $code $out $err"
# Only dated tags before the first v tag: still no previous tag.
new_repo "$work/prevnone" 1
gitq -C "$work/prevnone" tag 0.0.0-dev.1-aaaaaaa
gitq -C "$work/prevnone" commit -q --allow-empty -m c1
gitq -C "$work/prevnone" tag snapshot
gitq -C "$work/prevnone" tag v0.1.0
run_env "$work/prevnone" release 0.1.0
[ "$code" = 0 ] && [[ "$out" != *GORELEASER_PREVIOUS_TAG* ]] && pass "first release after dated tags: no GORELEASER_PREVIOUS_TAG" || bad "first release after dated tags: $code $out $err"

# Refusals print nothing on stdout.
new_repo "$work/untagged"
run_env "$work/untagged" release 0.1.0
check "untagged commit is refused" 1 "$code" "$err" "release-env:"
[ -z "$out" ] && pass "untagged commit: no export lines" || bad "untagged commit printed: $out"

new_repo "$work/dirty"
gitq -C "$work/dirty" tag v0.1.0
echo x >"$work/dirty/file.txt"
run_env "$work/dirty" release 0.1.0
check "dirty tree is refused" 1 "$code" "$err" "dirty"
[ -z "$out" ] && pass "dirty tree: no export lines" || bad "dirty tree printed: $out"

new_repo "$work/old"
gitq -C "$work/old" tag v0.1.0
gitq -C "$work/old" commit -q --allow-empty -m more
run_env "$work/old" release 0.1.0
check "tag not on HEAD is refused" 1 "$code" "$err" "release-env:"
[ -z "$out" ] && pass "tag not on HEAD: no export lines" || bad "tag not on HEAD printed: $out"

run_env "$work/stable" release
check "release without a version is refused" 1 "$code" "$err" "needs a version"
run_env "$work/stable" release v0.1.0
check "release with a leading v is refused" 1 "$code" "$err" "without the leading v"
run_env "$work/stable" bogus
check "unknown mode is refused" 1 "$code" "$err" "usage"

# Snapshot: untagged commit, and the dirty-tree fallback tag.
new_repo "$work/snap"
run_env "$work/snap" snapshot
sha="$(git -C "$work/snap" rev-parse HEAD)"
[ "$code" = 0 ] && [ "$(value VERSION)" = "0.0.0-dev.2+${sha:0:7}" ] && [ "$(value IMAGE_TAG_1)" = "main" ] && [ "$(value IMAGE_TAG_2)" = "sha-${sha:0:7}" ] && [ "$(value IMAGE_TAG_3)" = "0.0.0-dev.2-${sha:0:7}" ] &&
  [ -z "$(value IMAGE_TAG_4)" ] && pass "snapshot on an untagged commit" || bad "snapshot untagged: $code $out $err"
echo x >"$work/snap/file.txt"
run_env "$work/snap" snapshot
[ "$code" = 0 ] && [ "$(value TREE_STATE)" = "dirty" ] && [ "$(value IMAGE_TAG_1)" = "$(value VERSION | tr + -)" ] && [ -z "$(value IMAGE_TAG_2)" ] &&
  pass "snapshot on a dirty tree: VERSION with - is the fallback tag" || bad "snapshot dirty: $code $out $err"

# The Makefile variable RELEASE_ENV and `release-env.sh snapshot` give the same values (Makefile target release-env-print).
if command -v make >/dev/null 2>&1; then
  compare() {
    local name="$1" dir="$2" want got
    got="$(cd "$dir" && GIT_DIR="$dir/.git" GIT_WORK_TREE="$dir" make --no-print-directory -C "$repo_root" BUILDVERSION="$BUILDVERSION" release-env-print 2>&1)"
    want="$(cd "$dir" && eval "$(bash "$script" snapshot)" &&
      printf '%s=%s\n' VERSION "$VERSION" COMMIT "$COMMIT" TREE_STATE "$TREE_STATE" DATE "$DATE" \
        IMAGE_TAG_1 "$IMAGE_TAG_1" IMAGE_TAG_2 "$IMAGE_TAG_2" IMAGE_TAG_3 "$IMAGE_TAG_3" IMAGE_TAG_4 "$IMAGE_TAG_4")"
    if [ -n "$want" ] && [ "$got" = "$want" ]; then pass "Makefile RELEASE_ENV equals release-env.sh snapshot: $name"; else bad "Makefile RELEASE_ENV differs: $name
make:   $got
script: $want"; fi
  }
  compare "stable tag" "$work/stable"
  compare "rc tag" "$work/rc"
  compare "untagged commit" "$work/untagged"
  compare "dirty tree" "$work/snap"
else
  bad "make is not installed: the comparison with the Makefile did not run"
fi

exit "$fail"
