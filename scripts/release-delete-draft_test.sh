#!/usr/bin/env bash
# SPDX-FileCopyrightText: 2026 Robotelos contributors
# SPDX-License-Identifier: Apache-2.0

# Test of scripts/release-delete-draft.sh with a fake `gh` on PATH. The fake takes the script's real `--jq` filters
# from its arguments and applies them with the filter runner (gojq, jq or go run gojq, see release-filter-runner.sh):
#   gh api --paginate repos/R/releases --jq F   -> F on every fixture page (page*.json), page by page, as gh does
#   gh api repos/R/releases/ID --jq F           -> F on the fixture rel-ID.json (missing file: HTTP 404)
#   gh api -X DELETE repos/R/releases/ID        -> logged
# Run: make release-scripts-test
set -uo pipefail
here="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
# shellcheck source=scripts/release-test-lib.sh
source "$here/release-test-lib.sh"
# shellcheck source=scripts/release-filter-runner.sh
source "$here/release-filter-runner.sh"
work="$(mktemp -d)"
trap 'rm -rf "$work"' EXIT

require_filter_runner
echo "release-delete-draft_test: filter runner branch: $FILTER_BRANCH"
export FILTER_RUN_STR="${FILTER_RUN[*]}"

script="$here/release-delete-draft.sh"
fakebin="$work/fakebin"
mkdir -p "$fakebin"
cat >"$fakebin/gh" <<'FAKE'
#!/usr/bin/env bash
echo "$*" >>"$FAKE_GH_LOG"
filter=""
args=("$@")
for ((i = 0; i < ${#args[@]}; i++)); do
  [ "${args[i]}" = --jq ] && filter="${args[i + 1]}"
done
apply() { # shellcheck disable=SC2086
  $FILTER_RUN_STR -r "$filter" <"$1"; }
if [ "$1" = api ] && [ "$2" = -X ] && [ "$3" = DELETE ]; then
  [ "${FAKE_DELETE_FAIL:-}" != 1 ] || { echo "gh: HTTP 403: forbidden" >&2; exit 1; }
  exit 0
fi
if [ "$1" = api ] && [ "$2" = --paginate ]; then
  [ "${FAKE_LIST_FAIL:-}" != 1 ] || { echo "gh: HTTP 500: server error" >&2; exit 1; }
  [ -n "$filter" ] || { echo "fake gh: no --jq filter" >&2; exit 98; }
  for page in "$FAKE_DIR"/page*.json; do
    [ -e "$page" ] || continue
    apply "$page" || exit 1
  done
  exit 0
fi
if [ "$1" = api ] && [[ "$2" == repos/*/releases/* ]]; then
  id="${2##*/}"
  [ -n "$filter" ] || { echo "fake gh: no --jq filter" >&2; exit 98; }
  [ -e "$FAKE_DIR/rel-$id.json" ] || { echo "gh: Not Found (HTTP 404)" >&2; exit 1; }
  apply "$FAKE_DIR/rel-$id.json" || exit 1
  exit 0
fi
echo "fake gh: unexpected call: $*" >&2
exit 99
FAKE
chmod +x "$fakebin/gh"
export FAKE_GH_LOG="$work/gh.log"
export FAKE_DIR="$work/fx"

# rel_json ID TAG DRAFT: one release object.
rel_json() { printf '{"id":%s,"tag_name":"%s","draft":%s,"name":"x"}' "$1" "$2" "$3"; }
# pages "id:tag:draft,id:tag:draft;id:tag:draft": one JSON page file per ';' group, and rel-ID.json per release.
pages() {
  local pg rels r id tag draft n=0 body
  rm -rf "$FAKE_DIR"
  mkdir -p "$FAKE_DIR"
  local -a groups
  IFS=';' read -ra groups <<<"$1"
  for pg in "${groups[@]}"; do
    n=$((n + 1))
    body=""
    IFS=',' read -ra rels <<<"$pg"
    for r in "${rels[@]}"; do
      [ -n "$r" ] || continue
      IFS=: read -r id tag draft <<<"$r"
      body="${body:+$body,}$(rel_json "$id" "$tag" "$draft")"
      rel_json "$id" "$tag" "$draft" >"$FAKE_DIR/rel-$id.json"
    done
    printf '[%s]' "$body" >"$FAKE_DIR/page$n.json"
  done
}

run() {
  : >"$FAKE_GH_LOG"
  out="$(PATH="$fakebin:$PATH" RELEASE_TOKEN_CAN_WRITE="${GUARD-true}" bash "$script" "$@" 2>&1)"
  code=$?
}
deletes() { grep -c '^api -X DELETE ' "$FAKE_GH_LOG"; }
refetches() { grep -c '^api repos/robotelos/robotelos/releases/[0-9]* ' "$FAKE_GH_LOG"; }

pages "11:v0.1.0:true,12:v0.0.9:false"
run robotelos/robotelos 0.1.0
check "draft: matching draft is deleted" 0 "$code" "$out" "11"
grep -qx 'api -X DELETE repos/robotelos/robotelos/releases/11' "$FAKE_GH_LOG" && pass "draft: deleted by id" || bad "gh calls: $(cat "$FAKE_GH_LOG")"
[ "$(deletes)" = 1 ] && pass "draft: exactly one delete" || bad "deletes: $(cat "$FAKE_GH_LOG")"
[ "$(refetches)" = 1 ] && pass "draft: re-fetched by id before the delete" || bad "re-fetches: $(cat "$FAKE_GH_LOG")"

pages "21:v0.1.0:false"
run robotelos/robotelos 0.1.0
check "draft: published release with the same tag is kept" 0 "$code" "$out" "no draft"
[ "$(deletes)" = 0 ] && pass "draft: published not deleted" || bad "deleted a published release: $(cat "$FAKE_GH_LOG")"

pages "31:v0.2.0:true,32:v0.1.0-rc.1:true"
run robotelos/robotelos 0.1.0
check "draft: drafts of other tags are kept" 0 "$code" "$out" "no draft"
[ "$(deletes)" = 0 ] && pass "draft: other tags not deleted" || bad "deleted another tag: $(cat "$FAKE_GH_LOG")"

pages ""
run robotelos/robotelos 0.1.0
check "draft: no releases is ok" 0 "$code" "$out" "no draft"

pages "41:v0.1.0:true"
FAKE_LIST_FAIL=1 run robotelos/robotelos 0.1.0
check "draft: list error fails" 1 "$code" "$out" "release-delete-draft: FAIL"
[ "$(deletes)" = 0 ] && pass "draft: list error deletes nothing" || bad "deleted after a list error"

pages "51:v0.1.0:true"
FAKE_DELETE_FAIL=1 run robotelos/robotelos 0.1.0
check "draft: delete error fails" 1 "$code" "$out" "release-delete-draft: FAIL"

pages "61:v0.0.1:false,62:v0.0.2:true;63:v0.1.0:true,64:v0.1.0:false;65:v0.1.0:true"
run robotelos/robotelos 0.1.0
check "draft: three pages" 0 "$code" "$out"
grep -qx 'api -X DELETE repos/robotelos/robotelos/releases/63' "$FAKE_GH_LOG" && grep -qx 'api -X DELETE repos/robotelos/robotelos/releases/65' "$FAKE_GH_LOG" && [ "$(deletes)" = 2 ] && pass "draft: drafts of every page deleted, published kept" || bad "gh calls: $(cat "$FAKE_GH_LOG")"

# --- The token guard ---
pages "71:v0.1.0:true"
for g in "" false yes True 1; do
  GUARD="$g" run robotelos/robotelos 0.1.0
  check "draft: RELEASE_TOKEN_CAN_WRITE='$g' is refused" 1 "$code" "$out" "RELEASE_TOKEN_CAN_WRITE"
  [ ! -s "$FAKE_GH_LOG" ] && pass "draft: guard '$g' reaches no gh call" || bad "gh was called with guard '$g'"
done
out="$(env -u RELEASE_TOKEN_CAN_WRITE PATH="$fakebin:$PATH" bash "$script" robotelos/robotelos 0.1.0 2>&1)"
code=$?
check "draft: unset RELEASE_TOKEN_CAN_WRITE is refused" 1 "$code" "$out" "RELEASE_TOKEN_CAN_WRITE"

# --- The re-fetch by id before every DELETE ---
pages "81:v0.1.0:true"
rm "$FAKE_DIR/rel-81.json"
run robotelos/robotelos 0.1.0
check "draft: re-fetch error fails" 1 "$code" "$out" "release-delete-draft: FAIL"
[ "$(deletes)" = 0 ] && pass "draft: re-fetch error deletes nothing" || bad "deleted after a re-fetch error"

pages "82:v0.1.0:true"
rel_json 82 v0.1.0 false >"$FAKE_DIR/rel-82.json"
run robotelos/robotelos 0.1.0
check "draft: published meanwhile is not deleted" 1 "$code" "$out" "release-delete-draft: FAIL"
[ "$(deletes)" = 0 ] && pass "draft: published meanwhile gets no DELETE" || bad "deleted a release published meanwhile"

pages "83:v0.1.0:true"
rel_json 83 v0.9.9 true >"$FAKE_DIR/rel-83.json"
run robotelos/robotelos 0.1.0
check "draft: wrong tag on re-fetch fails" 1 "$code" "$out" "release-delete-draft: FAIL"
[ "$(deletes)" = 0 ] && pass "draft: wrong tag gets no DELETE" || bad "deleted after a tag mismatch"

pages "84:v0.1.0:true"
rel_json 99 v0.1.0 true >"$FAKE_DIR/rel-84.json"
run robotelos/robotelos 0.1.0
check "draft: id mismatch on re-fetch fails" 1 "$code" "$out" "release-delete-draft: FAIL"
[ "$(deletes)" = 0 ] && pass "draft: id mismatch gets no DELETE" || bad "deleted after an id mismatch"

pages "85:v0.1.0:true"
printf '{"id":85,"tag_name":"v0.1.0"}' >"$FAKE_DIR/rel-85.json"
run robotelos/robotelos 0.1.0
check "draft: missing draft field on re-fetch fails" 1 "$code" "$out" "release-delete-draft: FAIL"
[ "$(deletes)" = 0 ] && pass "draft: missing draft field gets no DELETE" || bad "deleted without a draft field"

for bad_version in latest v0.1.0 0.1 "0.1.0 " "0.1.0;x" "0.1.0+meta" "01.2.3" ""; do
  pages "71:v0.1.0:true"
  run robotelos/robotelos "$bad_version"
  check "draft: '$bad_version' is refused" 1 "$code" "$out" "release-delete-draft: FAIL"
  [ ! -s "$FAKE_GH_LOG" ] && pass "draft: '$bad_version' reaches no gh call" || bad "gh was called for '$bad_version'"
done
pages "71:v0.1.0:true"
run robotelos 0.1.0
check "draft: bad repo refused" 1 "$code" "$out" "release-delete-draft: FAIL"
run
check "draft: no arguments refused" 1 "$code" "$out" "usage"
exit "$fail"
