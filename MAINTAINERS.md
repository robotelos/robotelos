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

The checks that run before a real release are in `scripts/release-preflight.sh <version>` (ref is main, SemVer, tag exists neither locally nor on origin, higher than every other `v*` tag, HEAD is an ancestor of `origin/main`, the image `ghcr.io/robotelos/robotelos-control-plane:<version>` does not exist; every check fails closed). The workflow does not call it yet (W7b). `scripts/release-env.sh release <version>` prints the GoReleaser environment for the tag (version tags only: `X.Y` and `latest` are moved after the smoke test). Both are tested by `make release-scripts-test`.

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

If a release fails after the tag exists, use the next version; a published version is never overwritten.
