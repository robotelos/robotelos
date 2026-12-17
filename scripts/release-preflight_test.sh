#!/usr/bin/env bash
# SPDX-FileCopyrightText: 2026 Robotelos contributors
# SPDX-License-Identifier: Apache-2.0

# Test of scripts/release-preflight.sh with throwaway repositories (a bare origin and a clone) and a fake `docker` on
# PATH. Run: make release-scripts-test
set -uo pipefail
here="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
# shellcheck source=scripts/release-test-lib.sh
source "$here/release-test-lib.sh"
setup_work

script="$here/release-preflight.sh"
fakebin="$work/fakebin"
mkdir -p "$fakebin"
cat >"$fakebin/docker" <<'FAKE'
#!/usr/bin/env bash
# The fake docker of release-preflight_test.sh: FAKE_DOCKER_MODE says what the registry answers.
echo "$*" >>"$FAKE_DOCKER_LOG"
ref="${@: -1}"
case "$FAKE_DOCKER_MODE" in
  found) printf 'Name:      %s\nMediaType: application/vnd.oci.image.index.v1+json\n' "$ref" ;;
  notfound) echo "ERROR: $ref: not found" >&2; exit 1 ;;
  unknown) echo "ERROR: failed to resolve: MANIFEST_UNKNOWN: manifest unknown" >&2; exit 1 ;;
  http404) echo "ERROR: unexpected status from HEAD request: 404 Not Found" >&2; exit 1 ;;
  auth) echo "ERROR: failed to authorize: failed to fetch anonymous token: 401 Unauthorized: denied" >&2; exit 1 ;;
  denied) echo "ERROR: $ref: denied: requested access to the resource is denied" >&2; exit 1 ;;
  network) echo "ERROR: failed to do request: Head \"https://ghcr.io/v2/\": dial tcp: lookup ghcr.io: no such host" >&2; exit 1 ;;
  mixed) printf 'ERROR: %s: not found\nERROR: also denied: forbidden\n' "$ref" >&2; exit 1 ;;
  silent) exit 1 ;;
  chartdenied) # the images are absent; every chart answers with an authorization error
    if [[ "$ref" == */charts/* ]]; then echo "ERROR: $ref: denied: requested access to the resource is denied" >&2; else echo "ERROR: $ref: not found" >&2; fi
    exit 1 ;;
  onefound) # only the image named in FAKE_DOCKER_FOUND_IMAGE exists
    if [[ "$ref" == *"/$FAKE_DOCKER_FOUND_IMAGE:"* ]]; then printf 'Name:      %s\n' "$ref"; else echo "ERROR: $ref: not found" >&2; exit 1; fi ;;
  *) echo "fake docker: unknown mode" >&2; exit 99 ;;
esac
FAKE
chmod +x "$fakebin/docker"
export FAKE_DOCKER_LOG="$work/docker.log"

# The fake gh: FAKE_GH_MODE says what `gh api --paginate repos/.../releases --jq .[].tag_name` prints.
cat >"$fakebin/gh" <<'FAKE'
#!/usr/bin/env bash
echo "$*" >>"$FAKE_GH_LOG"
case "$FAKE_GH_MODE" in
  none) exit 0 ;;
  other) printf 'v0.0.9\nv0.1.0-rc.1\n' ;;
  published) printf 'v0.0.9\nv0.1.0\nv0.2.0\n' ;;
  draft) printf 'v0.2.0\nv0.1.0\n' ;;
  error) echo "gh: HTTP 403: Resource not accessible by integration" >&2; exit 1 ;;
  *) echo "fake gh: unknown mode" >&2; exit 99 ;;
esac
FAKE
chmod +x "$fakebin/gh"
export FAKE_GH_LOG="$work/gh.log"

# fresh NAME: a bare origin and a clone "$work/NAME" with two commits pushed to main; sets $repo and $origin.
fresh() {
  origin="$work/$1-origin.git"
  repo="$work/$1"
  git init -q --bare -b main "$origin"
  new_repo "$repo"
  gitq -C "$repo" remote add origin "$origin"
  gitq -C "$repo" push -q origin main
}

# preflight ARGS...: runs the script in $repo with the fake docker first on PATH; sets out and code.
# The environment: GITHUB_REF, FAKE_DOCKER_MODE (found by default so that a check that ought not to reach docker fails).
preflight() {
  : >"$FAKE_DOCKER_LOG"
  : >"$FAKE_GH_LOG"
  out="$(cd "$repo" && PATH="$fakebin:$PATH" bash "$script" "$@" 2>&1)"
  code=$?
}

export GITHUB_REF=refs/heads/main
export GITHUB_REPOSITORY=robotelos/robotelos
export GHCR_AUTHENTICATED=true
export RELEASE_TOKEN_CAN_WRITE=true
export FAKE_DOCKER_MODE=found
export FAKE_GH_MODE=none

# The good case, and the reference that is asked.
fresh good
FAKE_DOCKER_MODE=notfound preflight 0.1.0
check "all checks pass when the image is not found" 0 "$code" "$out" "does not exist"
grep -qx "buildx imagetools inspect ghcr.io/robotelos/robotelos-control-plane:0.1.0" "$FAKE_DOCKER_LOG" && pass "inspects ghcr.io/robotelos/robotelos-control-plane:0.1.0" || bad "docker calls: $(cat "$FAKE_DOCKER_LOG")"
gitq -C "$repo" tag v0.1.0-rc.1
gitq -C "$repo" push -q origin v0.1.0-rc.1
FAKE_DOCKER_MODE=notfound preflight 0.1.0
check "a lower existing rc tag does not block the final version" 0 "$code" "$out"
FAKE_DOCKER_MODE=notfound preflight --skip-image-and-release-checks 0.1.0
check "--skip-image-and-release-checks passes without asking docker" 0 "$code" "$out" "SKIPPED: image check"
[ ! -s "$FAKE_DOCKER_LOG" ] && pass "--skip-image-and-release-checks does not call docker" || bad "docker was called: $(cat "$FAKE_DOCKER_LOG")"

# The image check fails closed: only a clear "not found" is absence.
for mode in notfound unknown http404; do
  FAKE_DOCKER_MODE=$mode preflight 0.1.0
  check "image check: $mode means absent" 0 "$code" "$out"
done
FAKE_DOCKER_MODE=found preflight 0.1.0
check "image check: found fails" 1 "$code" "$out" "already exists"
for mode in auth denied network mixed silent; do
  FAKE_DOCKER_MODE=$mode preflight 0.1.0
  check "image check: $mode fails closed" 1 "$code" "$out" "cannot tell whether the image"
done
FAKE_DOCKER_MODE=bogus preflight 0.1.0
check "image check: docker exit 99 fails closed" 1 "$code" "$out" "cannot tell"
# No docker at all: the shell's own "not found" (exit 127) must not count as absence. A stub first on PATH answers exactly
# that, so the case never reaches a real docker or the real registry (it did once, and failed when the first packages
# existed: CI run of PR 136).
mkdir -p "$work/nodocker"
printf '#!/usr/bin/env bash\necho "docker: command not found" >&2\nexit 127\n' >"$work/nodocker/docker"
chmod +x "$work/nodocker/docker"
out="$(cd "$repo" && PATH="$work/nodocker:$(dirname "$(command -v git)"):/usr/bin:/bin" bash "$script" 0.1.0 2>&1)"
code=$?
check "image check: docker missing fails closed" 1 "$code" "$out" "cannot tell"

# Every other failure, one each; they all use --skip-image-and-release-checks to stay independent of docker.
GITHUB_REF=refs/heads/feature preflight --skip-image-and-release-checks 0.1.0
check "ref is not main" 1 "$code" "$out" "refs/heads/main"
GITHUB_REF=refs/tags/v0.1.0 preflight --skip-image-and-release-checks 0.1.0
check "ref is a tag" 1 "$code" "$out" "refs/heads/main"
GITHUB_REF="" preflight --skip-image-and-release-checks 0.1.0
check "ref is empty" 1 "$code" "$out" "refs/heads/main"
for bad_version in v0.1.1 1.2 01.2.3 0.1.1+build 0.1.1- "0.1.1 x" ""; do
  preflight --skip-image-and-release-checks "$bad_version"
  check "version '$bad_version' is refused" 1 "$code" "$out" "release-preflight: FAIL"
done
preflight --skip-image-and-release-checks
check "no version is refused" 1 "$code" "$out" "usage"

preflight --skip-image-and-release-checks 0.1.0-rc.1
check "tag exists locally" 1 "$code" "$out" "already exists locally"

# A tag that exists on origin only.
other="$work/good-other"
git clone -q "$origin" "$other"
gitq -C "$other" tag v0.3.0
gitq -C "$other" push -q origin v0.3.0
preflight --skip-image-and-release-checks 0.3.0
check "tag exists on origin only" 1 "$code" "$out" "already exists on origin"
preflight --skip-image-and-release-checks 0.2.0
check "a tag that only origin has makes the version not higher" 1 "$code" "$out" "not higher than v0.3.0"
gitq -C "$repo" tag v0.1.0-rc.5
preflight --skip-image-and-release-checks 0.1.0-rc.2
check "rc.2 is not higher than rc.5" 1 "$code" "$out" "not higher than"

# Equal precedence cannot be reached with another name, and the tag itself is covered by the existing-tag checks above.
# An unreachable origin fails closed.
fresh broken
gitq -C "$repo" remote set-url origin "$work/does-not-exist.git"
preflight --skip-image-and-release-checks 0.1.0
check "origin cannot be reached" 1 "$code" "$out" "git ls-remote failed"

# HEAD is not on origin/main.
fresh ahead
gitq -C "$repo" commit -q --allow-empty -m unpushed
preflight --skip-image-and-release-checks 0.1.0
check "HEAD is not an ancestor of origin/main" 1 "$code" "$out" "not an ancestor of origin/main"
# HEAD behind origin/main is an ancestor: allowed.
fresh behind
gitq -C "$repo" commit -q --allow-empty -m pushed
gitq -C "$repo" push -q origin main
gitq -C "$repo" reset -q --hard HEAD~1
FAKE_DOCKER_MODE=notfound preflight 0.1.0
check "HEAD behind origin/main is an ancestor" 0 "$code" "$out"
# A diverged branch is not.
gitq -C "$repo" commit -q --allow-empty -m diverged
preflight --skip-image-and-release-checks 0.1.0
check "diverged HEAD is refused" 1 "$code" "$out" "not an ancestor"


fresh seven
# The image check covers all seven images and needs GHCR_AUTHENTICATED=true (the workflow sets it after the login).
FAKE_DOCKER_MODE=notfound preflight 0.1.0
for img in robotelos-control-plane robotelos-data-plane robotelos-fleet-agent robotelos-operator robotelos-mcp-server robotelos-migrate robotelos-mcpmock; do
  grep -qx "buildx imagetools inspect ghcr.io/robotelos/$img:0.1.0" "$FAKE_DOCKER_LOG" && pass "inspects $img" || bad "$img not inspected: $(cat "$FAKE_DOCKER_LOG")"
done
for img in robotelos-control-plane robotelos-data-plane robotelos-fleet-agent robotelos-operator robotelos-mcp-server robotelos-migrate robotelos-mcpmock; do
  FAKE_DOCKER_MODE=onefound FAKE_DOCKER_FOUND_IMAGE=$img preflight 0.1.0
  check "image check: only $img exists" 1 "$code" "$out" "already exists"
done
# The two Helm charts (issue 659): a chart version that exists stops the release before the tag, like an image.
FAKE_DOCKER_MODE=notfound preflight 0.1.0
for c in robotelos-control robotelos-data; do
  grep -qx "buildx imagetools inspect ghcr.io/robotelos/charts/$c:0.1.0" "$FAKE_DOCKER_LOG" && pass "inspects the chart $c" || bad "chart $c not inspected: $(cat "$FAKE_DOCKER_LOG")"
done
for c in robotelos-control robotelos-data; do
  FAKE_DOCKER_MODE=onefound FAKE_DOCKER_FOUND_IMAGE=$c preflight 0.1.0
  check "chart check: only the chart $c exists" 1 "$code" "$out" "the chart ghcr.io/robotelos/charts/$c:0.1.0 already exists"
done
FAKE_DOCKER_MODE=chartdenied preflight 0.1.0
check "chart check: an authorization error fails closed" 1 "$code" "$out" "cannot tell whether the chart"
GHCR_AUTHENTICATED="" FAKE_DOCKER_MODE=notfound preflight 0.1.0
check "image check: not found without GHCR_AUTHENTICATED is refused" 1 "$code" "$out" "GHCR_AUTHENTICATED"
[ ! -s "$FAKE_DOCKER_LOG" ] && pass "refused without GHCR_AUTHENTICATED before calling docker" || bad "docker was called: $(cat "$FAKE_DOCKER_LOG")"
GHCR_AUTHENTICATED=false FAKE_DOCKER_MODE=notfound preflight 0.1.0
check "image check: GHCR_AUTHENTICATED=false is refused" 1 "$code" "$out" "GHCR_AUTHENTICATED"

# The release check: no GitHub release, draft or published, for the tag.
FAKE_DOCKER_MODE=notfound FAKE_GH_MODE=none preflight 0.1.0
check "release check: no releases passes" 0 "$code" "$out" "no GitHub release"
grep -qx "api --paginate repos/robotelos/robotelos/releases --jq .\[\].tag_name" "$FAKE_GH_LOG" && pass "release check: gh call" || bad "gh calls: $(cat "$FAKE_GH_LOG")"
FAKE_DOCKER_MODE=notfound FAKE_GH_MODE=other preflight 0.1.0
check "release check: other tags only passes" 0 "$code" "$out"
FAKE_DOCKER_MODE=notfound FAKE_GH_MODE=draft preflight 0.1.0
check "release check: a draft fails" 1 "$code" "$out" "release v0.1.0 already exists"
FAKE_DOCKER_MODE=notfound FAKE_GH_MODE=published preflight 0.1.0
check "release check: a published release fails" 1 "$code" "$out" "release v0.1.0 already exists"
FAKE_DOCKER_MODE=notfound FAKE_GH_MODE=error preflight 0.1.0
check "release check: a gh error fails closed" 1 "$code" "$out" "cannot list the GitHub releases"
FAKE_DOCKER_MODE=notfound FAKE_GH_MODE=bogus preflight 0.1.0
check "release check: gh exit 99 fails closed" 1 "$code" "$out" "cannot list"
RELEASE_TOKEN_CAN_WRITE="" FAKE_DOCKER_MODE=notfound preflight 0.1.0
check "release check: without RELEASE_TOKEN_CAN_WRITE is refused" 1 "$code" "$out" "RELEASE_TOKEN_CAN_WRITE"
[ ! -s "$FAKE_GH_LOG" ] && pass "refused without the flag before calling gh" || bad "gh was called: $(cat "$FAKE_GH_LOG")"
GITHUB_REPOSITORY="" FAKE_DOCKER_MODE=notfound preflight 0.1.0
check "release check: without GITHUB_REPOSITORY is refused" 1 "$code" "$out" "GITHUB_REPOSITORY"

# ---- --tag-push mode: the tag exists and was pushed; GITHUB_REF is refs/tags/v<version>. ----
export GITHUB_REF=refs/heads/main
# tagged NAME KIND: a fresh origin and clone with the tag v0.1.0 (KIND annotated or lightweight) on HEAD, pushed.
tagged() {
  fresh "$1"
  if [ "$2" = annotated ]; then gitq -C "$repo" tag -a -m release v0.1.0; else gitq -C "$repo" tag v0.1.0; fi
  gitq -C "$repo" push -q origin v0.1.0
}
for kind in annotated lightweight; do
  tagged "tp-$kind" "$kind"
  GITHUB_REF=refs/tags/v0.1.0 FAKE_DOCKER_MODE=notfound preflight --tag-push 0.1.0
  check "tag-push $kind: happy path" 0 "$code" "$out" "tag v0.1.0 is on HEAD"
  GITHUB_REF=refs/tags/v0.1.0 FAKE_DOCKER_MODE=notfound FAKE_GH_MODE=draft preflight --tag-push 0.1.0
  check "tag-push $kind: a draft release fails" 1 "$code" "$out" "already exists"
  GITHUB_REF=refs/tags/v0.1.0 FAKE_DOCKER_MODE=found preflight --tag-push 0.1.0
  check "tag-push $kind: an existing image fails" 1 "$code" "$out" "already exists"
  # A lower existing tag does not block; a higher one does.
  gitq -C "$repo" tag v0.0.9 HEAD
  GITHUB_REF=refs/tags/v0.1.0 FAKE_DOCKER_MODE=notfound preflight --tag-push 0.1.0
  check "tag-push $kind: a lower tag does not block" 0 "$code" "$out"
  gitq -C "$repo" tag v0.2.0 HEAD
  GITHUB_REF=refs/tags/v0.1.0 preflight --tag-push --skip-image-and-release-checks 0.1.0
  check "tag-push $kind: a higher existing tag fails" 1 "$code" "$out" "not higher than v0.2.0"
  GITHUB_REF=refs/tags/v0.1.1 preflight --tag-push --skip-image-and-release-checks 0.1.0
  check "tag-push $kind: ref names another tag" 1 "$code" "$out" "refs/tags/v0.1.0"
  GITHUB_REF=refs/heads/main preflight --tag-push --skip-image-and-release-checks 0.1.0
  check "tag-push $kind: ref is a branch" 1 "$code" "$out" "refs/tags/v0.1.0"
  GITHUB_REF="" preflight --tag-push --skip-image-and-release-checks 0.1.0
  check "tag-push $kind: ref is empty" 1 "$code" "$out" "refs/tags/v0.1.0"
  # The manual mode refuses the same tag ref.
  GITHUB_REF=refs/tags/v0.1.0 preflight --skip-image-and-release-checks 0.1.0
  check "manual mode: refuses a tag ref" 1 "$code" "$out" "refs/heads/main"
done

# The tag is not on HEAD: HEAD is one commit ahead of the tag (pushed to main).
tagged tp-ahead annotated
gitq -C "$repo" commit -q --allow-empty -m later
gitq -C "$repo" push -q origin main
GITHUB_REF=refs/tags/v0.1.0 preflight --tag-push --skip-image-and-release-checks 0.1.0
check "tag-push: tag is not on HEAD" 1 "$code" "$out" "HEAD"

# The local tag is missing.
tagged tp-nolocal lightweight
gitq -C "$repo" tag -d v0.1.0 >/dev/null
GITHUB_REF=refs/tags/v0.1.0 preflight --tag-push --skip-image-and-release-checks 0.1.0
check "tag-push: local tag missing" 1 "$code" "$out" "locally"

# The remote tag is missing.
fresh tp-noremote
gitq -C "$repo" tag v0.1.0
GITHUB_REF=refs/tags/v0.1.0 preflight --tag-push --skip-image-and-release-checks 0.1.0
check "tag-push: remote tag missing" 1 "$code" "$out" "origin"

# Local and remote tags differ (local on HEAD, remote on the first commit), annotated and lightweight.
for kind in annotated lightweight; do
  fresh "tp-differ-$kind"
  if [ "$kind" = annotated ]; then gitq -C "$repo" tag -a -m release v0.1.0; else gitq -C "$repo" tag v0.1.0; fi
  gitq -C "$repo" push -q origin HEAD~1:refs/tags/v0.1.0
  GITHUB_REF=refs/tags/v0.1.0 preflight --tag-push --skip-image-and-release-checks 0.1.0
  check "tag-push $kind: local and remote differ" 1 "$code" "$out" "differs"
done

# The tag commit is not on origin/main: HEAD is a commit on a side branch.
fresh tp-side
gitq -C "$repo" checkout -q -b side
gitq -C "$repo" commit -q --allow-empty -m side
gitq -C "$repo" tag -a -m release v0.1.0
gitq -C "$repo" push -q origin v0.1.0
GITHUB_REF=refs/tags/v0.1.0 preflight --tag-push --skip-image-and-release-checks 0.1.0
check "tag-push: tag commit is not on main" 1 "$code" "$out" "not an ancestor of origin/main"

# Bad usage and SemVer.
tagged tp-usage annotated
GITHUB_REF=refs/tags/v0.1 preflight --tag-push --skip-image-and-release-checks 0.1
check "tag-push: not SemVer" 1 "$code" "$out" "Semantic Versioning"
preflight --tag-push
check "tag-push: no version" 1 "$code" "$out" "usage"

exit "$fail"
