# Maintainers

Maintainers review contributions, make decisions about direction, and handle reports under the [Code of Conduct](CODE_OF_CONDUCT.md).

| Name | Area | Contact |
|---|---|---|
| Robert Winkler ([@RobWin](https://github.com/RobWin)) | Project lead; protocol and runtime | Open an issue, or raise a private concern through the repository security advisory form |

## Becoming a maintainer

Maintainers are added by the existing maintainers after sustained, good-quality contributions. A new maintainer needs the agreement of the current maintainers.

## Access to project resources

An existing maintainer must review and approve a collaborator before granting write or administrative repository access, or access to CI secrets, signing keys, release credentials or other sensitive project resources. Grant only the permissions needed for the person's responsibilities. Review access at least every six months and whenever responsibilities change; remove access promptly when it is no longer needed or the person leaves the maintainer team. Follow the [credential handling policy](SECURITY.md#maintainer-credentials-and-project-secrets) for secrets.

## Stepping down

A maintainer may step down at any time by telling the other maintainers. Remove the entry from this file in the same change.

## Releasing

The release procedure follows [ADR 0037](docs/adr/0037-release-versioning-and-publishing.md) and the plan [docs/architecture/release-and-publishing-plan.md](docs/architecture/release-and-publishing-plan.md) (R5). The dry run, the real release job (W7b2a), the smoke test and the publishing step (W7b2b) are built; **none of the real jobs has ever run**: the first run is the first release candidate.

### A real release

A real run (`dry_run` off, branch `main`) now ends **published**: the job `release` makes a draft, the job `smoke` checks it, and the job `promote` publishes it. For a stable version `promote` also moves the tags `X.Y` and `latest` of the images; a release candidate never moves them. **Never publish a draft by hand**: only a draft that passed the smoke test may be published. The single approval is the one on the environment `release`; `smoke` and `promote` have no environment of their own.

1. Start the workflow `release` on `main` with `version` and `dry_run` off. The jobs `dry run (snapshot)`, `gate` and `check the release environment` run first. The last one fails unless the environment `release` has at least one required reviewer (R5.1 below is a hard precondition; a `403` of its API call may mean that `GITHUB_TOKEN` cannot read environments, which is UNVERIFIED).
2. The job `release` waits for the approval of the environment `release`.
3. Order inside the job: tools, docker login to GHCR, preflight (with `GHCR_AUTHENTICATED=true` and `RELEASE_TOKEN_CAN_WRITE=true` set for that step), then the annotated tag `v<version>` (pushed with a masked one-time header, no `--force`), GoReleaser without `--snapshot` (version tag only on the images), digests of the seven images with a revision label check, `cosign sign` per digest, `cosign sign-blob --bundle` for `checksums.txt` uploaded to the draft, build provenance for `checksums.txt` and each image.
4. A step after GoReleaser started that fails or is cancelled deletes the draft of that version (`scripts/release-delete-draft.sh`). It never deletes the tag and never a published release. The lookup narrows a race, it is not atomic.
5. A failed run costs a version: the tag and any pushed images stay, so release the next version (`rc.2`).
6. The job `smoke` (`scripts/release-smoke.sh`) then checks the draft, the signatures, the provenance and the images by digest. Then the job `promote` (`scripts/release-promote.sh`) publishes the draft and, for a stable version, moves `X.Y` and `latest`.

**When the smoke test fails:** the tag and the draft stay (the cleanup of the job `release` does not run for a failure of `smoke`), nothing is published, and `X.Y` and `latest` did not move. Open the log of the job `smoke` and read the failing check. Fix the cause (on `main`, by a normal change). Then delete the draft by hand: `gh release delete v<version> --yes` (without `--cleanup-tag`: the tag stays and the version number is spent). Then release the next version (for example `rc.2`). A published version is never overwritten.

Deviation from plan R6.4: the smoke test does not install the charts on a kind cluster, because the charts are not published yet (plan R4 and R6). It checks the draft, the signatures, the provenance and the images only.

Helm charts (issue 659): the job `release` packages `robotelos-control` and `robotelos-data` once, attests them and attaches `<chart>-<version>.tgz` to the draft (54 assets in all; the charts are not in `checksums.txt`). The smoke test verifies their provenance and renders them with `helm template`. The job `promote` (`scripts/release-charts.sh publish`, called by `release-promote.sh`) checks each attached chart against the sha256 of the job `release` and its provenance, pushes it to `oci://ghcr.io/robotelos/charts`, signs and verifies it by digest, pulls it back by digest, and only then publishes the draft.

**Recovery after a failed promote:** re-run the failed job `promote` (not the whole workflow). A chart already in the registry with identical bytes is not pushed again (it is signed again); a chart that differs stops the run: never delete or overwrite it, delete the draft by hand and release the next version. If the release was already published, the re-run only verifies the charts (`release-charts.sh verify`); a chart missing then fails and needs a maintainer: release the next version.

Installers (plan R6.7): `scripts/install.sh` and `scripts/install.ps1` are attached to every release as `install.sh` and `install.ps1` (`release.extra_files` in `.goreleaser.yaml`) and listed in `checksums.txt` (`checksum.extra_files`), so the signed `checksums.txt` covers them. The smoke test therefore expects 52 assets in the draft: 24 archives (CLI, server, load and tools, six platforms each), 24 SBOMs, `checksums.txt`, `checksums.txt.sigstore.json` and the two installers, and it checks the installers against `checksums.txt` like the archives.

Not verified until the first real run (UNVERIFIED): `release.extra_files` and `checksum.extra_files` of `.goreleaser.yaml` (`goreleaser check` accepts them, but a snapshot skips the release pipe, so only a real draft shows that both files are attached under these names and listed in `checksums.txt`); the installers on macOS and Windows (CI covers Linux only).

Not verified until the first real run (UNVERIFIED): the jobs `smoke` and `promote` and their scripts never ran; the flags of `gh attestation verify` used by the smoke test; the `docker buildx imagetools create` call that moves `X.Y` and `latest`; the arguments of `cosign sign`, `cosign sign-blob --bundle` and `actions/attest-build-provenance` (and whether `attestations: write` is enough, plan R8.6); whether `GITHUB_TOKEN` with `actions: read` can read the environment protection rules; the draft lookup by `gh api --paginate .../releases` and `gh release upload` to a draft; the tag push by `http.extraheader` (and whether the preflight's `git ls-remote origin` needs a credential on a private repository, because the checkout keeps none); the image SBOMs (ADR decision 21, plan R5.15): the flags of `syft` with the `registry:` scheme, `cosign attest --type spdxjson` and `cosign verify-attestation`, and `--provenance=false` in `dockers_v2`.

Load test archive: `robotelos-load_<version>_<os>_<arch>` (archive id `load`, built from `cmd/robotelos-load`) is a third release archive, checksummed, SBOM-ed and signed through `checksums.txt` like the CLI and server archives. It has no image. UNVERIFIED until a real snapshot and release: the new archive in a GoReleaser run.

Tools archive and mock image (issue 529): `robotelos-tools_<version>_<os>_<arch>` (archive id `tools`) holds `robotelos-arc` (added 2026-12-29, issue 794), `robotelos-chat` and `robotelos-mcpmock`, checksummed, SBOM-ed and attested through `checksums.txt` like the other archives; the mock is also the seventh image `ghcr.io/robotelos/robotelos-mcpmock`. A release now holds 52 assets (24 archives, 24 SBOMs, checksums, bundle, two installers); `scripts/release-smoke.sh` expects exactly that, runs `--version` of the three tools from the linux_amd64 tools archive and checks that the mock image refuses `ROBOTELOS_MCPMOCK_AUTH=none` on `0.0.0.0` (bounded by `RELEASE_SMOKE_REFUSAL_TIMEOUT`, default 60 s; a timeout fails).

The new GHCR package `robotelos-mcpmock` starts private, like every new package. Order: (1) merge the change; (2) the next snapshot run on `main` pushes the image and so creates the package (its `verify` job fails with "set the package to public (MAINTAINERS.md)" until step 3: expected); (3) the owner sets the package to public and links it to the repository with the Write role for Actions; (4) only then release `0.1.0-rc.1`. UNVERIFIED: how check 6 of `scripts/release-preflight.sh` (lines 24-31) behaves for a package that is missing or private: it treats `NAME_UNKNOWN` and "denied" as "cannot tell" and fails, so a release before step 2 may be blocked there; nobody has seen the answer of GHCR for that case.

SBOMs: the archives carry GoReleaser SBOMs. Each of the seven images has a signed SPDX SBOM attestation per platform digest (linux/amd64 and linux/arm64, 14 in all), made by `scripts/release-sbom.sh` after the push; the smoke test verifies them. To read one: `cosign verify-attestation --type spdxjson --certificate-identity-regexp '^https://github.com/robotelos/robotelos/\.github/workflows/release\.yml@refs/(heads/main|tags/v.+)$' --certificate-oidc-issuer https://token.actions.githubusercontent.com ghcr.io/robotelos/<image>@<platform-digest>` (the SBOM is in the `payload` field, base64, under `.predicate`). The platform digests are listed by `docker buildx imagetools inspect ghcr.io/robotelos/<image>:<version>`. Not verified (UNVERIFIED): this command and the listing format.

### Start the manual job and the dry run

1. Open Actions, workflow `release`, `Run workflow`. Choose the branch `main` (any other branch fails the gate).
2. Enter `version` without the leading `v`, for example `0.1.0-rc.1` or `0.1.0`. Leave `dry_run` on (the default).
3. The job `dry run (snapshot)` builds every archive, SBOM and image with GoReleaser `--snapshot` and runs `scripts/release-verify.sh`. It has no secret, no write permission and pushes nothing. The same job runs on a pull request that changes a build file (`scripts/release-gate.sh` decides), so a change to `release.yml` is proven before the merge.
4. The job `gate` requires, for the commit of the run, a completed successful run of `ci.yml` and of `license.yml` (event `push` on `main`; the newest completed run counts). With `dry_run` on, nothing else runs and nothing is created; with it off, the jobs of "A real release" follow.

Requirements of the gate (plan R5.2): the run is on `refs/heads/main`; `ci.yml` and `license.yml` both have a successful run for that exact commit. Both workflows run on push events to `main` only for this check; runs of pull requests do not count. `license.yml` cancels a run in progress when a newer push arrives, so an older commit may have only a cancelled run. That fails closed. Fix it by opening the run and using "Re-run all jobs" (or "Re-run failed jobs" after a flaky job), or by pushing a new commit to `main` and releasing from that one.

The checks that run before a real release are in `scripts/release-preflight.sh [--tag-push] <version>` (every check fails closed). Manual mode: ref is `refs/heads/main`, SemVer, the tag exists neither locally nor on origin, the version is higher than every other `v*` tag, HEAD is an ancestor of `origin/main`. Tag-push mode (`--tag-push`): `GITHUB_REF` is exactly `refs/tags/v<version>`, the peeled commit of the tag is the same locally, on origin and HEAD, it is an ancestor of `origin/main`, and the version is higher than every other `v*` tag. Both modes then check that none of the seven images `ghcr.io/robotelos/robotelos-{control-plane,data-plane,fleet-agent,operator,mcp-server,migrate,mcpmock}:<version>` exists, and that no GitHub release, published or draft, exists for `v<version>`. `scripts/release-digests.sh [--revision <commit>] <version>` prints the seven `image@sha256:` references. The job `release` calls the preflight, the digests and `release-env.sh` (never run yet). `scripts/release-env.sh release <version>` prints the GoReleaser environment for the tag: only the exact version tag (no sha tag; `X.Y` and `latest` are added by the promote step after the smoke test). All are tested by `make release-scripts-test`.

Environment variables the preflight needs, which the workflow must set (without them the check refuses):

- `GHCR_AUTHENTICATED=true`: set by the workflow after `docker/login-action` for GHCR. The login must come before the preflight. An anonymous "not found" is not trusted for a private package.
- `RELEASE_TOKEN_CAN_WRITE=true`: set in the job where `contents: write` is granted. GitHub lists draft releases only to a token with push access; without it a draft would be invisible and the check could pass wrongly. An empty list with the flag means "no release".
- `GITHUB_REPOSITORY`: set by GitHub.

**First release, UNVERIFIED:** what GHCR answers for a package that does not exist yet is not verified. `NAME_UNKNOWN` and `denied` are treated as "cannot tell" and fail, which can block the very first release `0.1.0` (no package exists before the first push). Verify it once before the first release: log in with a token that may read packages and run `docker buildx imagetools inspect ghcr.io/robotelos/robotelos-control-plane:0.0.0-none`. If the answer is a clear "not found" (`manifest unknown`, `404`), nothing is needed. If it is `NAME_UNKNOWN` or `denied`, record the exact text here and add it to `image_absent` in `scripts/release-preflight.sh` with a test, only for the packages that do not exist yet; do not weaken the check for existing packages.

### One-time settings of the repository owner (plan R5.1)

Not done until ticked here, in the change that does it.

- [ ] Actions may write packages in the organization.
- [x] R5.1 Environment `release` (done 2026-12-03 with `gh api`): the required reviewer is the owner (`RobWin`, self-approval allowed because there is one maintainer); deployments are limited to the branch `main` (the manual job runs on `main`; a `v*` tag policy is not set because the tag-push fallback is not built). The job `check the release environment` refuses a real release if the reviewers are missing.
- [x] Tag ruleset `release tags are immutable` for `v*` (done 2026-12-03, ruleset id 28672825): blocks update, deletion and non-fast-forward; repository admins may bypass. Creation is NOT restricted: the API refused the GitHub Actions app as a bypass actor ("must be part of the ruleset source or owner organization"), so a creation rule would also block the workflow's own tag push. The fallback of this item applies: the approval of the environment `release` alone gates tag creation.
- [ ] After the first push, set every package to public and link it to the repository (default visibility is private). Anonymous pulls and the anonymous smoke test depend on this.
- [ ] Allowed actions: restrict to GitHub-owned actions plus the pinned third-party actions that the workflows use (`goreleaser/goreleaser-action`, `docker/*` (setup-buildx-action, login-action), `anchore/sbom-action`, `sigstore/cosign-installer`, and GitHub's `actions/attest-build-provenance`), and require full-length commit SHAs.

### Notes for the release job

- Built, not run: the job `release` runs only for `workflow_dispatch` on `refs/heads/main` with `dry_run` off, and uses the environment `release`, which must be limited to `main` and `v*` tags (R5.1) so that approval cannot be given on a feature branch.
- `cosign verify` must accept both identities `refs/heads/main` (the workflow runs from main when it creates the tag) and `refs/tags/v*`: `--certificate-identity-regexp '^https://github.com/robotelos/robotelos/\.github/workflows/release\.yml@refs/(heads/main|tags/v.+)$'`. The regexp must stay identical to the one in `scripts/release-smoke.sh`. Not run against a real signature yet.
- Build provenance is requested with `attestations: write` (plan R8.6, open until a run shows it is enough).
- Built, not run (W7b2b): the jobs `smoke` and `promote`. `smoke` has `contents: write` because a draft is visible only to a token with push access, and `packages: read` and `attestations: read` because signatures and images live in GHCR (private until R5.1). Its pull is authenticated; an anonymous smoke test needs public packages (R5.1).
- A tag pushed with `GITHUB_TOKEN` starts no other workflow, so everything runs in the one manual run.

If a release fails after the tag exists, the tag stays (plan R5.7): use the next version (for example `rc.2`); a published version is never overwritten. A failed run normally deletes its own draft (step "Delete the draft release after a failure"); if one is left, for example because that step failed too, delete only the draft with `gh release delete v<version> --yes` and do NOT add `--cleanup-tag`, which would delete the tag. Images already pushed under that version stay too; the next version does not reuse them.

## Snapshots

FIRST RUN 2026-12-04 (run 47355140039, version `0.0.0-dev.61+ac78b8b`): the login with the workflow token, the push of the per-architecture tags, `imagetools create`, keyless `cosign sign` of all six images and `helm push` of both charts WORKED; chart signing was denied (`write_package`, the chart packages were not linked to the repository) and skipped the archive upload and the `verify` job (fixed by PR 136; the re-run on main, run 47394107627, `0.0.0-dev.66+40b7c85`, succeeded: both jobs green and the `snapshot-archives` artifact uploaded). `.github/workflows/snapshot.yml` publishes a snapshot of `main` to GHCR after a push to `main`, nightly, and on a manual run on `main` (plan R5.3, R5.5). A snapshot is not a release: it never carries `latest`, `X.Y` or a release version, and a tagged head or a dirty tree publishes nothing (the scripts act only when the version contains `+` and the tree is clean).

- Images (seven, `ghcr.io/robotelos/<image>`), multi-architecture (amd64 and arm64): `main`, `sha-<short>` and the snapshot version with `+` written `-` (for example `0.0.0-dev.17-31af28a`). As an implementation detail, the per-architecture source tags `<snapshot tag>-amd64` and `<snapshot tag>-arm64` (the local GoReleaser tags) are pushed as well, and nothing else.
- Charts: `oci://ghcr.io/robotelos/charts/robotelos-control` and `.../robotelos-data` at the snapshot version (`0.0.0-dev.17+31af28a`). The registry stores the `+` as `_` (`0.0.0-dev.66_40b7c85`); `helm pull --version 0.0.0-dev.61+ac78b8b` and the install script accept the `+` form (verified 2026-12-04, run 47394107627; the CI job `chart-registry` checks it on every pull request).
- Pull and install locally:

```sh
docker pull ghcr.io/robotelos/robotelos-control-plane:main
helm pull oci://ghcr.io/robotelos/charts/robotelos-control --version <snapshot version>
helm pull oci://ghcr.io/robotelos/charts/robotelos-data --version <snapshot version>
```

- After the first run, set every new package (seven images, two charts) to public and link it to the repository (package settings on GitHub). Until then the job `verify` fails with "set the package to public (MAINTAINERS.md)"; that is the expected state of the first run and must not be masked.
- The two chart packages of the first run (`charts/robotelos-control`, `charts/robotelos-data`) were created before `Chart.yaml` carried `sources`, so GHCR did not link them to the repository and the workflow token could not sign them (run 47355140039, `permission_denied: write_package`). Once per package: package settings, "Manage Actions access", add this repository with the Write role. New packages are linked by the annotation helm derives from `sources`.
- Signing identity of snapshots: `https://github.com/robotelos/robotelos/.github/workflows/snapshot.yml@refs/heads/main` (issuer `https://token.actions.githubusercontent.com`). The release identity (`release.yml`) and the regexp of `scripts/release-smoke.sh`, `install.sh` and `install.ps1` are not widened: those verify releases only.
- Archives (R5.16, issue #311): the archives, `checksums.txt` and its bundle `checksums.txt.sigstore.json` are GitHub pre-releases. A push to `main` replaces the rolling pre-release `snapshot` (delete with its tag, then create on the commit; `scripts/snapshot-release.sh`); the nightly schedule also creates one dated pre-release `<version with + as ->` (for example `0.1.1-dev.12-abc1234`) once. A `workflow_dispatch` run publishes no archives. Never `latest`, never a `v` tag. They are also kept as workflow artifacts for 14 days. Anyone can check the rolling one without a login and without Go: `curl -fsSLO https://github.com/robotelos/robotelos/releases/download/snapshot/checksums.txt`, an archive named in it with `curl -fsSL -o "$name" "https://github.com/robotelos/robotelos/releases/download/snapshot/${name//+/%2B}"` (`+` written `%2B` in the URL, the plain name on disk), then `grep "  $name$" checksums.txt | sha256sum -c -`; the job `verify-release` does that with `scripts/snapshot-release-verify.sh`. Ran on `main` on 2026-12-11 (run 48802726781): the pre-release `snapshot` holds the archives, `checksums.txt` and its bundle, and the job `verify-release` passed. Verified on 2026-12-11 in the pull request for #311 (a throwaway workflow, run 48778042130, `gh` 2.106.0): the workflow token creates and deletes a non-`v` pre-release and its tag and creates the same tag again; GitHub keeps the `+` in asset names (downloads answer 200 with `+` and with `%2B`). UNVERIFIED: the dated nightly pre-release (the schedule has not fired since the merge); the `snapshot.yml` signature of `checksums.txt` (the installers do not accept it); for a moment between delete and create the rolling assets give 404, and every push sends a release notification. A run whose commit is no longer the head of `main` publishes nothing (intended for the rolling `snapshot`); when a push lands during the nightly build (up to 60 minutes), that day's dated pre-release is lost. Retention of old snapshot tags and dated pre-releases (R5.8, #311 slice 3), the UI image and provenance are not done.
- UNVERIFIED until the first run: the GHCR login with the workflow token, keyless signing, the push of GoReleaser's local tags, anonymous pulls. The first run is a `workflow_dispatch` of `snapshot.yml` on `main`.
