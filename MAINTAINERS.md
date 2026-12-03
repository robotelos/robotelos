# Maintainers

Maintainers review contributions, make decisions about direction, and handle reports under the [Code of Conduct](CODE_OF_CONDUCT.md).

| Name | Area | Contact |
|---|---|---|
| Robert Winkler ([@RobWin](https://github.com/RobWin)) | Project lead; protocol and runtime | Open an issue, or raise a private concern through the repository security advisory form |

## Becoming a maintainer

Maintainers are added by the existing maintainers after sustained, good-quality contributions. A new maintainer needs the agreement of the current maintainers.

## Stepping down

A maintainer may step down at any time by telling the other maintainers. Remove the entry from this file in the same change.

## Releasing

The release procedure follows [ADR 0037](docs/adr/0037-release-versioning-and-publishing.md) and the plan [docs/architecture/release-and-publishing-plan.md](docs/architecture/release-and-publishing-plan.md) (R5). **Only the dry run is built.** The real release job is not built yet (W7b); the workflow fails on purpose when asked for it.

### Start the manual job and the dry run

1. Open Actions, workflow `release`, `Run workflow`. Choose the branch `main` (any other branch fails the gate).
2. Enter `version` without the leading `v`, for example `0.1.0-rc.1` or `0.1.0`. Leave `dry_run` on (the default).
3. The job `dry run (snapshot)` builds every archive, SBOM and image with GoReleaser `--snapshot` and runs `scripts/release-verify.sh`. It has no secret, no write permission and pushes nothing. The same job runs on a pull request that changes a build file (`scripts/release-gate.sh` decides), so a change to `release.yml` is proven before the merge.
4. The job `gate` requires, for the commit of the run, a completed successful run of `ci.yml` and of `license.yml` (event `push` on `main`; the newest completed run counts). With `dry_run` off, the step `not-built-yet` fails with "the real release job is not built yet (W7b)". Nothing is created.

Requirements of the gate (plan R5.2): the run is on `refs/heads/main`; `ci.yml` and `license.yml` both have a successful run for that exact commit. Both workflows run on push events to `main` only for this check; runs of pull requests do not count. `license.yml` cancels a run in progress when a newer push arrives, so an older commit may have only a cancelled run. That fails closed. Fix it by opening the run and using "Re-run all jobs" (or "Re-run failed jobs" after a flaky job), or by pushing a new commit to `main` and releasing from that one.

The checks that run before a real release are in `scripts/release-preflight.sh [--tag-push] <version>` (every check fails closed). Manual mode: ref is `refs/heads/main`, SemVer, the tag exists neither locally nor on origin, the version is higher than every other `v*` tag, HEAD is an ancestor of `origin/main`. Tag-push mode (`--tag-push`): `GITHUB_REF` is exactly `refs/tags/v<version>`, the peeled commit of the tag is the same locally, on origin and HEAD, it is an ancestor of `origin/main`, and the version is higher than every other `v*` tag. Both modes then check that none of the six images `ghcr.io/robotelos/robotelos-{control-plane,data-plane,fleet-agent,operator,mcp-server,migrate}:<version>` exists, and that no GitHub release, published or draft, exists for `v<version>`. `scripts/release-digests.sh [--revision <commit>] <version>` prints the six `image@sha256:` references. The workflow does not call any of them yet (W7b2). `scripts/release-env.sh release <version>` prints the GoReleaser environment for the tag: only the exact version tag (no sha tag; `X.Y` and `latest` are added by the promote step after the smoke test). All are tested by `make release-scripts-test`.

Environment variables the preflight needs, which the workflow must set (without them the check refuses):

- `GHCR_AUTHENTICATED=true`: set by the workflow after `docker/login-action` for GHCR. The login must come before the preflight. An anonymous "not found" is not trusted for a private package.
- `RELEASE_TOKEN_CAN_WRITE=true`: set in the job where `contents: write` is granted. GitHub lists draft releases only to a token with push access; without it a draft would be invisible and the check could pass wrongly. An empty list with the flag means "no release".
- `GITHUB_REPOSITORY`: set by GitHub.

**First release, UNVERIFIED:** what GHCR answers for a package that does not exist yet is not verified. `NAME_UNKNOWN` and `denied` are treated as "cannot tell" and fail, which can block the very first release `0.1.0` (no package exists before the first push). Verify it once before the first release: log in with a token that may read packages and run `docker buildx imagetools inspect ghcr.io/robotelos/robotelos-control-plane:0.0.0-none`. If the answer is a clear "not found" (`manifest unknown`, `404`), nothing is needed. If it is `NAME_UNKNOWN` or `denied`, record the exact text here and add it to `image_absent` in `scripts/release-preflight.sh` with a test, only for the packages that do not exist yet; do not weaken the check for existing packages.

### One-time settings of the repository owner (plan R5.1)

Not done until ticked here, in the change that does it.

- [ ] Actions may write packages in the organization.
- [ ] Environment `release`: required reviewers are the maintainers; deployment branches and tags: `main` and the pattern `v*` only.
- [ ] Tag ruleset for `v*`: restrict updates and deletions. Restricting creation to maintainers while the GitHub Actions app can create the tag is **UNVERIFIED**: whether the Actions app can be a bypass actor for the creation rule must be tried. Fallback if it cannot: leave creation open to the workflow and rely on the approval of the `release` environment alone to gate it.
- [ ] After the first push, set every package to public and link it to the repository (default visibility is private). Anonymous pulls and the anonymous smoke test depend on this.
- [ ] Allowed actions: restrict to GitHub-owned actions plus the pinned third-party actions that the workflows use (`goreleaser/goreleaser-action`, `docker/*`, `anchore/sbom-action`, and later `sigstore/cosign-installer`), and require full-length commit SHAs.

### Notes for the real release job (W7b): not built yet

All of this is a plan, not behavior.

- Not built yet: the job needs the check `github.ref == refs/heads/main` and the `release` environment limited to `main` and `v*` tags, so that approval cannot be given on a feature branch.
- Not built yet: `cosign verify` must accept both identities `refs/heads/main` (the workflow runs from main when it creates the tag) and `refs/tags/v*`: `--certificate-identity-regexp '^https://github.com/robotelos/robotelos/\.github/workflows/release\.yml@refs/(tags/v.*|heads/main)$'`.
- Not built yet: build provenance needs the permission `attestations: write` (plan R8.6, open).
- Not built yet: the anonymous smoke test needs public packages (R5.1). Until they are public, the first release candidate smoke test uses an authenticated pull.
- Not built yet: a tag pushed with `GITHUB_TOKEN` starts no other workflow, so everything runs in the one manual run.

If a release fails after the tag exists, the tag stays (plan R5.7): use the next version (for example `rc.2`); a published version is never overwritten. A failed run may leave a DRAFT GitHub release. Delete only the draft with `gh release delete v<version> --yes` and do NOT add `--cleanup-tag`, which would delete the tag. Images already pushed under that version stay too; the next version does not reuse them.
