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
  *) echo "fake docker: unknown mode" >&2; exit 99 ;;
esac
FAKE
chmod +x "$fakebin/docker"
export FAKE_DOCKER_LOG="$work/docker.log"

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
  out="$(cd "$repo" && PATH="$fakebin:$PATH" bash "$script" "$@" 2>&1)"
  code=$?
}

export GITHUB_REF=refs/heads/main
export FAKE_DOCKER_MODE=found

# The good case, and the reference that is asked.
fresh good
FAKE_DOCKER_MODE=notfound preflight 0.1.0
check "all checks pass when the image is not found" 0 "$code" "$out" "does not exist"
grep -qx "buildx imagetools inspect ghcr.io/robotelos/robotelos-control-plane:0.1.0" "$FAKE_DOCKER_LOG" && pass "inspects ghcr.io/robotelos/robotelos-control-plane:0.1.0" || bad "docker calls: $(cat "$FAKE_DOCKER_LOG")"
gitq -C "$repo" tag v0.1.0-rc.1
gitq -C "$repo" push -q origin v0.1.0-rc.1
FAKE_DOCKER_MODE=notfound preflight 0.1.0
check "a lower existing rc tag does not block the final version" 0 "$code" "$out"
FAKE_DOCKER_MODE=notfound preflight --skip-image-check 0.1.0
check "--skip-image-check passes without asking docker" 0 "$code" "$out" "SKIPPED: image check"
[ ! -s "$FAKE_DOCKER_LOG" ] && pass "--skip-image-check does not call docker" || bad "docker was called: $(cat "$FAKE_DOCKER_LOG")"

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
# No docker at all: the shell's own "not found" must not count as absence.
out="$(cd "$repo" && PATH="$(dirname "$(command -v git)"):/usr/bin:/bin" bash "$script" 0.1.0 2>&1)"
code=$?
if [ "$code" = 1 ] && [[ "$out" == *"cannot tell"* ]]; then pass "image check: docker missing fails closed"; else
  # A machine whose git directory also holds docker cannot run this case.
  if command -v docker >/dev/null 2>&1 && [ "$code" != 1 ]; then echo "skip image check: docker missing (docker is on the minimal PATH)"; else bad "docker missing: $code $out"; fi
fi

# Every other failure, one each; they all use --skip-image-check to stay independent of docker.
GITHUB_REF=refs/heads/feature preflight --skip-image-check 0.1.0
check "ref is not main" 1 "$code" "$out" "refs/heads/main"
GITHUB_REF=refs/tags/v0.1.0 preflight --skip-image-check 0.1.0
check "ref is a tag" 1 "$code" "$out" "refs/heads/main"
GITHUB_REF="" preflight --skip-image-check 0.1.0
check "ref is empty" 1 "$code" "$out" "refs/heads/main"
for bad_version in v0.1.1 1.2 01.2.3 0.1.1+build 0.1.1- "0.1.1 x" ""; do
  preflight --skip-image-check "$bad_version"
  check "version '$bad_version' is refused" 1 "$code" "$out" "release-preflight: FAIL"
done
preflight --skip-image-check
check "no version is refused" 1 "$code" "$out" "usage"

preflight --skip-image-check 0.1.0-rc.1
check "tag exists locally" 1 "$code" "$out" "already exists locally"

# A tag that exists on origin only.
other="$work/good-other"
git clone -q "$origin" "$other"
gitq -C "$other" tag v0.3.0
gitq -C "$other" push -q origin v0.3.0
preflight --skip-image-check 0.3.0
check "tag exists on origin only" 1 "$code" "$out" "already exists on origin"
preflight --skip-image-check 0.2.0
check "a tag that only origin has makes the version not higher" 1 "$code" "$out" "not higher than v0.3.0"
gitq -C "$repo" tag v0.1.0-rc.5
preflight --skip-image-check 0.1.0-rc.2
check "rc.2 is not higher than rc.5" 1 "$code" "$out" "not higher than"

# Equal precedence cannot be reached with another name, and the tag itself is covered by the existing-tag checks above.
# An unreachable origin fails closed.
fresh broken
gitq -C "$repo" remote set-url origin "$work/does-not-exist.git"
preflight --skip-image-check 0.1.0
check "origin cannot be reached" 1 "$code" "$out" "git ls-remote failed"

# HEAD is not on origin/main.
fresh ahead
gitq -C "$repo" commit -q --allow-empty -m unpushed
preflight --skip-image-check 0.1.0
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
preflight --skip-image-check 0.1.0
check "diverged HEAD is refused" 1 "$code" "$out" "not an ancestor"

exit "$fail"
