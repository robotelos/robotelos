# ADR 0037: Release versioning and publishing

- **Status:** Accepted, 2026-12-03 (proposed 2026-12-02). The owner agreed on 2026-12-03 that decisions 11 and 13 to 23 stand as written; owner decisions 1 to 10 and decision 12 were agreed before. Implementation is partial: R1, R2 and R3 are done; R4 to R8 are not.
- **Implemented:** partly. Slices R1 (the version package, `--version` and `robotelos version`, decision 12) and R2, and R3 (R3.1 to R3.9 done: the snapshot is verified by `make release-snapshot` on Windows and by the CI job `release build (snapshot)`, which ran on a pull request, see the plan R3.7; R3.6 by a Go test, R3.9 is a config line not exercised by it; archive SBOMs are proven in CI, image SBOMs are not) are built on the branch `feat/release-and-binaries`; the spikes were run on 2026-12-03. Checked on 2026-12-02 at `418aca1`, before R1: the repository had no git tag, no `.goreleaser.yaml`, no `internal/version` package, and no workflow that publishes an image, a chart or a GitHub Release (`.github/workflows` holds `ci.yml`, `flake.yml`, `license.yml`, `site.yaml`).
- **Date:** 2026-12-02
- **Scope:** How a build gets its version, which artifacts a release consists of, where they are published, how snapshots of `main` differ from releases, and how artifacts are signed. Not the product's API versioning, not the release of an agent (the compiled release of ADR 0013), not the documentation site.
- **Depends on:** [ADR 0008](0008-license-strategy.md), [ADR 0011](0011-two-servers-control-and-data-plane.md), [ADR 0013](0013-separate-control-plane-and-data-plane-databases.md), [ADR 0033](0033-monorepo-application-boundaries.md) (monorepo), [ADR 0034](0034-fleet-agent-and-operator-ownership.md) (fleet agent). Touches ADR 0033: see "Conflicts with accepted decisions".
- **Evidence:** the code and build files named in "Context" were read on 2026-12-02, not run. The statements about GoReleaser v2, cosign and GitHub come from the owner's research pass of 2026-12-02; the ones that were not confirmed are listed under "Not verified". Update 2026-12-03: R1 and R2 are done, R3 is done (R3.1 to R3.6, R3.8, R3.9 verified by `make release-snapshot` on Windows; R3.7 ran in CI on a pull request: its job succeeded, while other jobs of the same run failed in voice packages this branch does not touch; archive SBOMs proven in CI, image SBOMs not; arm64 images built on a runner without QEMU and inspected, not run), and the spikes R8.1, R8.4 and R8.5 were run (results in the plan, R8 table); the two Dockerfiles of decisions 16 and 17 were built on linux/amd64 and linux/arm64 and checked by hand with `--version` and the image contents.
- **Plan and tasks:** [architecture/release-and-publishing-plan.md](../architecture/release-and-publishing-plan.md).

## In short

**Problem.** Six release binaries were built without version information, and images, charts and versions had no single scheme.

**Options.**

- A VERSION file in the repository
- Version variables in each main package
- Only Go build info
- Version from the git tag, one version package

**Decision.** The git tag is the only source of the version, injected into one `internal/version` package. Images and charts are published under `ghcr.io/robotelos`.

## Decided by the owner (2026-12-02)

1. **Registry.** GitHub Container Registry only. No Docker Hub, no Homebrew tap, no Scoop bucket for now.
2. **Trigger.** A release is cut by a git tag `vX.Y.Z` (or `vX.Y.Z-rc.N`). There are two ways to make it, and both run the same workflow steps: **(a) the manual job (the normal way)**, a `workflow_dispatch` of `release.yml` with the inputs `version` and `dry_run`, which checks the version, runs the gate, waits for the approval of the protected `release` environment, creates the tag on the commit it runs on, and releases; **(b) pushing the tag by hand**, which stays supported. Only the release workflow creates a Release; the snapshot workflow creates only pre-releases of snapshots, never with a version tag (decision 20; amended 2026-12-10 with the owner's OK). Amended 2026-12-02 on the owner's wish that releasing be one click. A tag created with the workflow's own `GITHUB_TOKEN` does not start another workflow, so the manual job tags and releases inside one workflow run. `dry_run` runs `goreleaser release --snapshot` and publishes nothing. Consequence for signatures: the signing identity of a manual release is the workflow at `refs/heads/main`, of a tag-push release `refs/tags/v...`; a `cosign verify` must accept both.
3. **Visibility.** The repository, the images and the charts are public.
4. **First release.** `v0.1.0`, preceded by `v0.1.0-rc.1`.
5. **Version stamping follows Go practice** and the way Kubernetes (`component-base/version`, `hack/lib/version.sh`), Argo CD (`common/version.go`, `-X` flags, dirty marker) and Gardener (build flags, effective version) do it: variables in one package, set by the linker, never edited by hand.
6. **Build once.** Each binary is compiled once per platform. Images package the prebuilt binary. No compiler runs inside a release image build.
7. **Tool.** GoReleaser v2, open source edition, as it works today:
   - `dockers_v2` is the current image pipe; `dockers` and `docker_manifests` are deprecated.
   - The image build context is a temporary directory that holds `linux/amd64/<binary>` and `linux/arm64/<binary>`; the Dockerfile uses `ARG TARGETPLATFORM`.
   - `extra_files` takes no wildcards.
   - `--snapshot` builds local images per architecture and pushes nothing.
   - The nightly feature is Pro only, so a nightly is a scheduled workflow that runs `release --snapshot`.
   - GoReleaser has no Helm support. Charts are built with `helm package --version X --app-version X` and pushed with `helm push oci://ghcr.io/<org>/charts`.
   - `goreleaser-action` installs neither buildx, cosign nor syft and does not log in to GHCR. The checkout needs `fetch-depth: 0`. The job needs `contents: write`, `packages: write` and `id-token: write`.
8. **Supply chain.** cosign keyless signatures for images, the checksums file and the charts; build provenance; SBOMs.
9. **The released CLI** needs no Robotelos server image and links no server code. *Changed by the Amendment 2026-12-27: `dev up` runs the published server images, so the released CLI needs them. It still links no server code.*
10. **A local installation without Kubernetes** must be possible, including more than one fleet on one machine. It is its own slice (R7 of the plan) with its own design check.

## Context

What exists on `main` (read at `418aca1`):

- **Six release binaries** under `cmd/`: `robotelos` (CLI), `robotelos-control-plane`, `robotelos-data-plane`, `robotelos-fleet-agent`, `robotelos-operator`, `robotelos-mcp-server`. Each `main.go` only calls `Execute()` of an application package (`runtime/app/*`, `operator/app/*`). `make binaries` builds them with `-trimpath` and no linker flags (`Makefile`, target `binary-%`).
- **No version.** Three applications each carry a private function that reads `runtime/debug.ReadBuildInfo` for the telemetry attribute `service.version`, and they disagree on the fallback: `"dev"` in `runtime/controlplane/app/main.go` and `runtime/dataplane/app/main.go`, `"devel"` in `runtime/app/cli/main.go` and `operator/app/fleetagent/main.go`. The MCP server and the operator report none. No binary answers `--version`. The CLI has no `version` command.
- **Images compile inside the image.** `deploy/app/Dockerfile` (one file, `ARG APP`, used by `make image-%`) runs `go build` and `go-licenses save` in a `golang` stage. `deploy/runtime/Dockerfile` (deleted in issue 306) builds a combined image with `/controlplane`, `/dataplane`, `/migrate`, `/mcp` and three migration directories; `deploy/gateway/Dockerfile` (deleted in issue 306) and `deploy/harness/Dockerfile` are older variants. `ui/Dockerfile` builds the Next.js application; it is not a Go binary.
- **The charts pull nothing.** `deploy/helm/robotelos-control/values.yaml` says "Images are built by scripts/k8s-install.sh and loaded into kind, never pulled" and names `robotelos-runtime:dev` and `robotelos-ui:dev`; `robotelos-data` names `robotelos-runtime:dev`, `robotelos-runtime-operator:e2e`, `robotelos-fleet-agent:e2e` and `robotelos/robotelos-data-plane:dev`. Both `Chart.yaml` files say `version: 0.1.0`, `appVersion: "dev"`. The combined runtime image is the default; per-binary images are optional overrides (`images.controlPlane`, `mcp.image`, `gateway.image`, `engine.image`).
- **Migrations in the charts** run the binary `/migrate` (`runtime/cmd/migrate`, not one of the six) from the combined image, against SQL directories copied into that image. The data chain (`db/data/migrations`) is applied alone because it shares version numbers with the control chain.
- **The image organization is not settled.** The only Robotelos image reference with a registry is `ghcr.io/robotelos-ai/robotelos-harness:dev` in `deploy/harness/k8s/harness.yaml`. The repository is `github.com/robotelos/robotelos`.
- **The CLI links server code.** `robotelos dev up` runs the gateway in the CLI process (`runtime/internal/devstack` imports `runtime/dataplane/gateway`, `runtime/dataplane` and `runtime/internal/persistence/postgres`). It needs Docker for PostgreSQL (`postgres:16-alpine`) and no Robotelos image. `robotelos db migrate` linked the PostgreSQL driver, and `robotelos db rotate-epoch` linked the control plane; the latter is now `robotelos-control-plane rotate-epoch --yes` (R7a PR3). ADR 0033 allows this ("The same CLI binary also composes explicitly isolated adapters for local development and database administration") and `.golangci.yml` exempts `dev.go`, `run.go` and (until R7a PR3) `rotateepoch.go` from the management client rule.
- **CI** has no release job. `.github/release.yml` already groups the generated release notes by label.

## Decision

11. **One organization path.** Images are `ghcr.io/robotelos/<name>`, charts are `oci://ghcr.io/robotelos/charts/<chart>`. The organization equals the repository owner, so the workflow's `GITHUB_TOKEN` can push without a personal token. `ghcr.io/robotelos-ai/...` is corrected.

12. **One version package: `internal/version`** at the repository root. *Agreed by the owner on 2026-12-02, when they approved starting slice R1 on this design; built in R1.*
    - Why this path: the root `internal/` directory is importable by every package of the module and by nothing outside it, and it already holds what several applications share (`internal/serviceconfig` is used by `runtime/` and `operator/`). The package imports the standard library only, so no rule of `internal/architecture` or of Depguard is touched. An architecture test pins that.
    - Variables `Version`, `Commit`, `TreeState`, `Date`, set with `-ldflags "-X github.com/robotelos/robotelos/internal/version.<Name>=<value>"`.
    - Fallback when the linker set nothing: `runtime/debug.ReadBuildInfo` (the module version, and the settings `vcs.revision`, `vcs.time`, `vcs.modified`), so `go install .../cmd/robotelos@v0.1.0` and a plain `go build` in a checkout still report something true. Last fallback: `dev`.
    - `Info` with lower-camel JSON tags (`version`, `commit`, `treeState`, `buildDate`, `goVersion`, `platform`); `Get() Info`. A module version of `""` or `(devel)` counts as "not set" (an image build without `.git` reports `(devel)`), and a leading `v` is removed from the version whether it came from the linker or from the build information. For a plain build `buildDate` is `vcs.time`, the commit time.
    - `String(name)` returns one line, for example `robotelos-control-plane 0.1.0 (commit abc1234, built 2026-12-02T10:00:00Z, go1.27.4)`; a dirty tree adds `dirty, ` after the commit, and an unknown commit or date prints `unknown`. The platform is in the JSON only.
    - `HandleFlag(name, args, w) bool` prints that line when `--version` is the only argument. Every `cmd/*/main.go` calls it before `Execute()`, so a version query needs no configuration, no telemetry and no database. It handles only the sole argument, so it cannot collide with Cobra (CLI) or the operator's flag set.
    - Every server logs one line at start with `version` and `commit`, and passes the version to `otelsetup` as `service.version`. The private functions named in "Context" are removed.
    - `robotelos version [-o text|json]` prints the CLI's `Info`.
    - `Date` is the commit time, not the build time, so that two builds of one commit are equal.

13. **The git tag is the only source of the version.** There is no `VERSION` file. The version without the leading `v` is what binaries, images and charts carry; the tag and the GitHub Release keep the `v`. The tags of snapshot pre-releases (decision 20) carry no `v` and are not version tags. One program computes every derived value (version, image tags, chart version) from `git describe`, and Make, the Windows script and the workflows call it, so the rule exists once and has tests.

14. **Version formats.**

    | Build | Git state | `Version` | Image tags | Chart version (OCI tag) |
    |---|---|---|---|---|
    | Release | tag `v0.1.0` | `0.1.0` | `0.1.0` pushed by the release; the promote step adds `0.1` and `latest` after the smoke test (decision 19) | `0.1.0` |
    | Release candidate | tag `v0.2.0-rc.1` | `0.2.0-rc.1` | `0.2.0-rc.1` | `0.2.0-rc.1` |
    | Snapshot of `main` after a release | `v0.1.0-12-gabc1234` | `0.1.1-dev.12+abc1234` | `main`, `sha-abc1234`, `0.1.1-dev.12-abc1234` | `0.1.1-dev.12+abc1234` (`0.1.1-dev.12_abc1234`) |
    | Snapshot of `main` after a release candidate | `v0.2.0-rc.1-5-gabc1234` | `0.2.0-rc.1.dev.5+abc1234` | `main`, `sha-abc1234`, `0.2.0-rc.1.dev.5-abc1234` | `0.2.0-rc.1.dev.5+abc1234` (`..._abc1234`) |
    | Before the first tag | no tag, N commits on the branch | `0.0.0-dev.N+abc1234` | as a snapshot | as a snapshot |
    | Uncommitted changes | dirty tree | the above with `.dirty` appended to the build metadata; `TreeState` is `dirty` | never published | never published |

    - Release images carry only the exact version tag and no `sha-` tag: a release candidate and its final release can sit on one commit, so a sha tag would be overwritten. The commit is in the image label `org.opencontainers.image.revision`. `scripts/buildversion` still computes `sha-`, `X.Y` and `latest` for a tagged commit (it describes the commit); `scripts/release-env.sh release` keeps only the exact version, and `scripts/release-env.sh snapshot` passes the computed tags through, so a snapshot workflow must not push `latest` or the version tag on a tagged `main` head.
    - The snapshot after a release raises the patch number, so it sorts after the release. The snapshot after a release candidate appends `.dev.N` instead: `0.2.0-dev.5` would sort before `0.2.0-rc.1` under Semantic Versioning, `0.2.0-rc.1.dev.5` sorts between `rc.1` and `rc.2`.
    - `+` is not allowed in an image tag, so the image tag uses `-`. Helm writes `+` as `_` in an OCI tag and reads it back.
    - The short SHA is 7 characters, fixed by the program and not by git's own abbreviation. `Date` is the commit time in UTC (RFC 3339, `Z`). With no `+` in the version yet, the dirty marker is `+dirty` (`0.1.0+dirty`); otherwise `.dirty` is appended (`0.0.0-dev.12+abc1234.dirty`). A dirty tree has no image tags and no chart version, and the program reports `IS_PUBLISHABLE=false`. A shallow clone is refused with a message that names `fetch-depth: 0`.
    - `latest` and `X.Y` move only for a release without a pre-release part. A release candidate never moves them. `main` moves only for a snapshot of `main`.
    - Every image carries the OCI labels `org.opencontainers.image.source`, `.version`, `.revision`, `.created`, `.licenses` (`Apache-2.0`), `.title`.

15. **Artifacts.**

    | Artifact | Content | Built by | Published to |
    |---|---|---|---|
    | CLI archive `robotelos_<version>_<os>_<arch>` | `robotelos`, `LICENSE`, third-party license texts | GoReleaser `builds`, `archives`; linux, darwin, windows on amd64 and arm64 | GitHub Release |
    | Server archive `robotelos-server_<version>_<os>_<arch>` | `robotelos-control-plane`, `robotelos-data-plane`, `robotelos-fleet-agent`, `robotelos-mcp-server`, `robotelos-migrate`, licenses | the same | GitHub Release |
    | Load test archive `robotelos-load_<version>_<os>_<arch>` | `robotelos-load` (developer load test tool), `LICENSE`, third-party license texts | GoReleaser `builds`, `archives`; linux, darwin, windows on amd64 and arm64; archive only, no image, not installed by the installers | GitHub Release |
    | Tools archive `robotelos-tools_<version>_<os>_<arch>` (added 2026-12-15, issue 529) | `robotelos-arc` (specification and issue-plan tool, added 2026-12-29, issue 794), `robotelos-chat` (terminal chat client), `robotelos-mcpmock` (the mock MCP server without its database mode), `LICENSE`, third-party license texts per binary | GoReleaser `builds`, `archives`; linux, darwin, windows on amd64 and arm64; installed by the installers only with `--tools` (`-Tools` on Windows), issue 530 | GitHub Release |
    | `checksums.txt`, its signature, SBOMs | | GoReleaser `checksum`, `sboms`; signed by a workflow step (decision 21) | GitHub Release |
    | Image `robotelos-control-plane` | the binary, licenses | GoReleaser `dockers_v2`, linux amd64 and arm64 | `ghcr.io/robotelos/robotelos-control-plane` |
    | Image `robotelos-data-plane` | the binary (roles `gateway`, `engine`, `dispatch`), licenses | the same | `ghcr.io/robotelos/robotelos-data-plane` |
    | Image `robotelos-fleet-agent` | the binary, licenses | the same | `ghcr.io/robotelos/robotelos-fleet-agent` |
    | Image `robotelos-operator` | the binary, licenses | the same | `ghcr.io/robotelos/robotelos-operator` |
    | Image `robotelos-mcp-server` | the binary, licenses | the same | `ghcr.io/robotelos/robotelos-mcp-server` |
    | Image `robotelos-migrate` | the migrate binary and the three migration chains | the same | `ghcr.io/robotelos/robotelos-migrate` |
    | Image `robotelos-mcpmock` (added 2026-12-15, issue 529) | the binary, licenses; no environment set, so its default address is the container loopback; it refuses `ROBOTELOS_MCPMOCK_AUTH=none` off loopback | the same | `ghcr.io/robotelos/robotelos-mcpmock`; no chart yet (issue 555) |
    | Image `robotelos-ui` | the Next.js standalone server, the licence texts of its production packages under `/licenses`; no image optimizer (sharp bundles LGPL-3.0 libvips, so `images.unoptimized` and pnpm `ignoredOptionalDependencies: sharp`; amended 2026-12-17, issue 660) | `docker/build-push-action` (a Node build, not GoReleaser) | `ghcr.io/robotelos/robotelos-ui` |
    | Chart `robotelos-control` | | `helm package`, `helm push` | `oci://ghcr.io/robotelos/charts/robotelos-control`, and the `.tgz` on the GitHub Release |
    | Chart `robotelos-data` | | the same | `oci://ghcr.io/robotelos/charts/robotelos-data` |
    | ~~Quickstart Compose file~~ (amended 2026-12-16: not on `v0.1.0-rc.1`, required by `v0.1.0`; amended 2026-12-27, decided, not built: **no quickstart Compose file is released; `dev up` takes its place**, see "Amendment 2026-12-27") | | | not released |

    Not released in `v0.1.0`: the harness image (`deploy/harness`, "Not built or run in CI yet" by its own header), the voice gateway (`voice/Dockerfile`, built with cgo, so it cannot follow rule 6 without a cross toolchain), the console (`apps/console`), the chart `robotelos-observability-dev` (development only), and a CLI image.

16. **One image per binary; the combined runtime image is retired.** The image name is the binary name, which is what `make image-%` and the chart overrides already assume. The release Dockerfile only copies: a pinned distroless base (`gcr.io/distroless/static-debian12:nonroot` by digest), `ARG TARGETPLATFORM`, `COPY $TARGETPLATFORM/<binary>`, the license directory, `USER nonroot`, `ENTRYPOINT`. The entrypoint of every image is the fixed path `/usr/local/bin/app`: the Dockerfiles `COPY $TARGETPLATFORM/<binary>` to it, because `ENTRYPOINT` cannot use an `ARG`. No `ENV` and no `EXPOSE` are kept (the charts set the environment). A test (`internal/architecture/release_dockerfile_test.go`) holds the Dockerfiles to an allowlist of instructions. The charts move from `images.runtime` with a `command:` per container to one image per container. `deploy/app/Dockerfile` stays for local builds until the local scripts use the release path; `deploy/runtime/Dockerfile` and `deploy/gateway/Dockerfile` are deleted when nothing refers to them (done in issue 306, with their `k8s` example manifests).

17. **Migrations get their own image and binary name.** `runtime/cmd/migrate` is built as `robotelos-migrate`. R8.4 is answered (spike of 2026-12-03): a directory works in `extra_files`, so the migrate image copies the three chains directly, `db/migrations` to `/migrations/app`, `db/control/migrations` to `/migrations/control` and `db/data/migrations` to `/migrations/data`. The embed fallback (all three chains inside the binary, one selected by a setting) is not needed.

18. **Charts.** Chart `version` and `appVersion` are set at package time and are equal. Each image value is `registry` / `repository` : `tag`, with `tag` empty by default and falling back to `.Chart.AppVersion`; an optional digest wins over the tag. The registry is one value, so a mirror is one override.

19. **Publication is gated, and `latest` moves last.** The release workflow runs the full gate before anything is built. GoReleaser creates the GitHub Release as a draft. A smoke test then installs the published artifacts (CLI archive, images and charts on kind). Only when it passes does the workflow publish the draft and, for a stable version, move `latest` and `X.Y`. A broken release therefore never becomes what a new user gets by default. A published version is never overwritten: a fix is a new tag. The tag `snapshot` of the rolling snapshot pre-release (decision 20) is the one mutable tag; it is not a version tag.

20. **Snapshots.** Every push to `main` and a nightly schedule run `goreleaser release --snapshot`, then the workflow itself pushes the per-architecture images, joins them into multi-architecture tags, and pushes the charts with the snapshot version. A snapshot is a GitHub pre-release: a Release object marked pre-release, never marked `latest` and never on a version tag (amended 2026-12-10 with the owner's OK; it replaces "a snapshot is not a GitHub Release; its archives are workflow artifacts"). Its assets are the CLI and server archives, the `robotelos-load` and `robotelos-tools` archives (every `*.tar.gz` and `*.zip` of the build), `checksums.txt` and its cosign bundle; its notes name the snapshot version and the commit.
    - A push to `main` replaces the rolling pre-release `snapshot`: its tag is moved to the commit and its assets are replaced, so exactly one release `snapshot` exists. The nightly run does the same and also creates one dated pre-release, at most one per day, tagged `<snapshot version>-<sha7>` with `-` and never `+` (the snapshot version with its `+` written `-`, as in the image tag of decision 14, for example `0.1.1-dev.12-abc1234`). A `workflow_dispatch` run still pushes images and charts but publishes no archives; pull requests publish nothing. Like images and charts, nothing is published for a tagged head or a dirty tree.
    - Amended 2026-12-30 with the owner's OK (issue #1137): the rolling `snapshot` moves forward only. A run replaces it when its commit is on `main` and is the published commit or newer; the commit does not have to be the head of `main`. An older commit leaves it alone, and so does a diverged one, with a warning. When the release or its tag is missing, only the head of `main` is published. The nightly run creates its dated pre-release also when it skips the rolling one, but a waiting run can still be cancelled by a newer one (the concurrency group of `snapshot.yml`). The new rule is tested with a fake `gh` only; it has not run on GitHub.
    - Permissions are per job, not per step: a separate job that holds `contents: write` publishes the pre-releases. The 14-day workflow artifacts stay, as the hand-over of the archives from the build job to that job.
    - Signing: `snapshot.yml` signs only image and chart digests today. The publish job adds `cosign sign-blob --bundle` for `checksums.txt`, keyless, with the identity `https://github.com/robotelos/robotelos/.github/workflows/snapshot.yml@refs/heads/main`. The installers (`install.sh`, `install.ps1`) and `scripts/release-smoke.sh` accept only the release identity (`release.yml`, decision 21) and are not widened, so they do not accept a snapshot signature. The arguments are UNVERIFIED (Not verified 2, plan R8.2). Decision 21 for releases is unchanged.
    - A release run must ignore the non-`v` tags (`snapshot` and the dated tags) when it looks up the previous tag for its release notes. The current tag is already fixed: `release.yml` evaluates `scripts/release-env.sh release`, which exports `GORELEASER_CURRENT_TAG`. The previous tag is at risk, because a manual release runs on the commit that carries the tag `snapshot` and the dated tags have no fixed names. Both are built: `.goreleaser.yaml` sets `git.ignore_tags: [snapshot, "[0-9]*"]` (globs for `git describe --exclude`; proven with a real `goreleaser release --snapshot` of v2.20.3 in a throwaway repository on 2026-12-11: without it the previous tag was `0.1.1-dev.12-abc1234`, with it `v0.1.0-rc.1`), and because its later filter matches exact names, `scripts/release-env.sh release` also exports `GORELEASER_PREVIOUS_TAG`, the nearest `v*` tag, and none for the first release (tests in `scripts/release-env_test.sh`).
    - Verified on 2026-12-11: the workflow token with `contents: write` may create and delete non-`v` tags and create Releases under the repository's rulesets (a throwaway workflow in the pull request that builds the publish job, run 48778042130; plan R5.16). A tag is never moved: the script deletes the release with its tag and creates it again, and the test did the same.
    - A scheduled job deletes snapshot images and charts older than 30 days and never touches a version tag, `latest` or `main`. Dated pre-releases older than 30 days and their tags are deleted with the same job (plan R5.8, after spike R8.7); the rolling `snapshot` is never deleted.

21. **Signing and provenance.** cosign keyless (GitHub OIDC), run in workflow steps by digest after the push (not GoReleaser `signs`; amended 2026-12-03 with the owner's OK), signs every image digest, `checksums.txt` and every chart digest. SBOMs are generated for archives (GoReleaser `sboms`) and for images (per-platform signed SPDX attestations made by `cosign attest` after the push; amended 2026-12-03, owner agreed; see Not verified 1a). Build provenance is attested for archives and images. The quickstart shows the `cosign verify` command with the expected identity (the release workflow of this repository, at `refs/tags/v*` for a release made by pushing a tag, or at `refs/heads/main` for one made by the manual job; the command accepts both, see decision 2).

22. **The CLI stops linking server code** (owner decision 9). `robotelos dev up` starts the released server binaries as child processes: it looks next to its own executable, then on `PATH`, and refuses a server whose major and minor version differ from its own. A transitive architecture test replaces the Depguard exemption of `dev.go`. `db migrate` left the CLI for `robotelos-migrate`. `db rotate-epoch` is now `robotelos-control-plane rotate-epoch --yes`, which reads `ROBOTELOS_CONTROL_DATABASE_URL` (R7a PR3). The one link that stays for `v0.1.0`, by decision, is the `test` command to the engine (`runtime/dataplane/*`); it leaves later in its own released binary.

    **Amended 2026-12-27 (decided, not built):** `dev up` is to run the server components from published images pinned by digest, not from server binaries as child processes. The server binaries path stays as an option (the flag name `--runtime=process` is proposed, not fixed). A CLI without embedded digests refuses to start the images; it never falls back to a tag. `dev up` is for local development and trying out only, never production (that is Helm). The sentences above describe what is built today; the reasons, the build order and the replacement of the Compose file are in "Amendment 2026-12-27".

23. **Parity.** `robotelos version` reports the build of the client, which is not a Control API capability, so the parity rule (CLI, MCP, web UI) does not apply to it. The MCP server reports its build in the `serverInfo` of `initialize` (today the literal `"v1"` in `runtime/internal/mcpapi/mcpapi.go`), and the UI shows the version it was built from. A "server version" call of the Control API is not part of this ADR; if it is added, it is added to all three surfaces.

## Conflicts with accepted decisions

- **ADR 0033** (Accepted) lets the CLI compose "explicitly isolated adapters for local development and database administration". Owner decision 9 and decision 22 end the local development part of that sentence. ADR 0033 is amended when decision 22 is built, not before.
- **ADR 0011** (Accepted) keeps two server programs with roles. Nothing here merges them: the "same binary started again as a fleet" of owner decision 10 is realised with the existing three server binaries (see the plan, slice R7), unless the owner asks for one multiplexing binary (open question 2).

## Alternatives considered

- **A `VERSION` file in the repository.** It needs a commit for every release and can disagree with the tag. Argo CD and Gardener keep such a file; Kubernetes derives the version from `git describe`. A tag-only scheme has one source.
- **Variables in each `main` package** (GoReleaser's default `main.version`). Six copies, and library code (telemetry, startup log) cannot read them.
- **Only `debug.ReadBuildInfo`, no linker flags.** It works for `go install module@version`, but a build from a checkout reports a pseudo-version that is not the tag-derived snapshot version, and a build from a source archive reports nothing.
- **Compile inside the image** (today's `deploy/app/Dockerfile`). The binary in the image is then not the binary in the archive, the arm64 image needs emulation or a cross build inside Docker, and the build depends on `.dockerignore`.
- **Keep the combined runtime image as the released image.** Smaller chart change, but one image then holds four binaries with different exposure, and its tag says nothing about which process runs.
- **ko** for images. It builds from source per image, which breaks "build once", and it does not produce the archives.
- **A separate chart repository on GitHub Pages.** OCI in GHCR needs no index file, and signing and retention work as for images.
- **A rolling `nightly` GitHub Release made by GoReleaser.** Rejected: it is a GoReleaser Pro feature. The hand-written replacement with `gh release` (the rolling pre-release `snapshot` and the dated nightly pre-releases of decision 20) was accepted by the owner on 2026-12-10, because workflow artifacts can be downloaded only by people logged in to GitHub.

## Consequences

- A stranger can install a named version from public artifacts and verify where it was built.
- The charts change shape (one image per container, tag from `appVersion`). `scripts/k8s-install.sh`, `scripts/k8s-e2e.sh` and `deploy/helm/README.md` change with them.
- Two image build paths exist until the local scripts use the release path. The plan removes the old one; until then they can drift.
- `--version` is handled before configuration is read. A process started with only `--version` never starts a server, which is the point, and is a behaviour change for anyone who passed that string by accident.
- Snapshot publishing on every push to `main` costs CI minutes and registry storage; the retention job bounds the storage. The rolling pre-release `snapshot` replaces its assets and does not grow; the dated pre-releases grow by one per day until the retention job deletes them (plan R5.8).
- Moving `latest` after the smoke test means a failed smoke test leaves a draft release and versioned images that nobody is pointed to. They are deleted by hand or superseded by the next tag.
- The CLI archive alone no longer runs a local stack: `dev up` needs the server archive next to it. (Amended 2026-12-27, decided, not built: `dev up` is to need only the CLI and Docker, because it runs the published images; see "Amendment 2026-12-27".)

## Amendment 2026-12-17: release charts (issue 659)

Each release publishes `robotelos-control` and `robotelos-data` to `oci://ghcr.io/robotelos/charts` at the release version. The job `release` packages each chart once (`scripts/release-charts.sh package`, after the tag), attests the `.tgz` by subject path and attaches it to the draft (not in `checksums.txt`); the preflight refuses an existing chart version. The job `smoke` verifies the provenance of the attached charts and renders them. The charts are pushed after the smoke test, in the job `promote`, which checks each `.tgz` against the sha256 of the job `release` and its provenance, pushes exactly that file, signs and verifies it by digest, and only then publishes the draft. This differs from the issue, which put the signature check in the smoke test. UNVERIFIED until the first real run.

## Amendment 2026-12-27: `dev up` runs published images (issues 1018 and 1019)

**Status of this amendment: decided by the owner, not built.** Today `dev up` still runs server binaries as child processes (decision 22 as written) and no Compose file is released. Nothing below is implemented; the journey test of issue 1019 (`cli/journey`) starts red and names the first missing step.

1. **Decision 22.** `robotelos dev up` runs the server components (control plane, data plane, migrate, and later the fleet agent, the MCP server and the UI) from the published images, each pinned by digest, as containers on private Docker networks with ports open only on the loopback address. Docker and the CLI are the only things to install. The binaries path stays: a flag selects it (`--runtime=process` is a proposed name) and it keeps the version check of decision 22.
2. **Decision 15.** No quickstart Compose file is released. `dev up` takes its place: the row of the artifact table is struck. The 2026-12-16 condition "the Compose path is built and used before `v0.1.0`" (plan R5.11, R6.2) is replaced by: before `v0.1.0`, the opt-in journey test of issue 1019 passes against the artifacts of a release candidate, on a machine with only the released CLI and Docker. Whether `v0.1.0` waits for all seven slices of issue 1018 or only for the slices the journey needs is not decided here; the journey test shows which step is still missing. Precondition (2026-12-27): the journey test cannot be the `v0.1.0` gate yet. It first needs Docker access (with the safeguards in `cli/journey/README.md`) and the checks for steps 2 to 6; until then it only shows that step 1 fails.
3. **Build order (decisions 15, 19 and 20).** Today one GoReleaser run builds the CLI and the images, and the digests are read afterwards (`release.yml`, step "Digests of the seven images", `scripts/release-digests.sh`). A CLI that embeds the digests must be built after the images are pushed and their digests are known. The release and snapshot workflows change accordingly (slice 7 of issue 1018, before any release). A CLI built without embedded digests (a local build, a snapshot of a branch) refuses to start the images and says so; it never falls back to a tag, because a tag can move.
4. **Per-installation trust.** Each installation makes its own local certificate authority for the control API, the fleet connection and the MCP server, so no insecure flag is needed. The server rules do not change.
5. **Not production.** `dev up` is for local development and trying the platform out. It is never a production deployment; production is the Helm charts (decision 18).
6. **Open before it is built:** how the local certificate authority is generated and trusted on each operating system; the image list of the stack; the Ollama image. The data database of `dev up` must get per-installation names or an ownership check before any test may give it access to Docker, because today `dev up` adopts an existing container and volume of the same name (see `cli/journey/README.md`).

## Amendment 2026-12-29: robotelos-arc in the tools archive (issue 794)

The tools archive also holds `robotelos-arc`, the tool that checks the specification under `architecture/arc` and keeps issue plans. Every contributor and coding agent uses it, so it gets the same builds, signature and installers as the other developer tools. It stays out of the CLI archive, the server archive and the images, because no production binary may contain it. The number of archives and release assets does not change.

## Not verified

1. (Resolved 2026-12-03, R8.1.) `dockers_v2` builds linux/amd64 and linux/arm64 images from prebuilt binaries on a Linux runner without QEMU: in the CI log of job 144107525976 `docker buildx inspect --bootstrap` lists no linux/arm64 platform, and the arm64 images were built and their architecture inspected. Copy-only Dockerfiles need no emulation. The arm64 images were inspected, not run.
1a. Image SBOMs. The archive SBOMs are proven in CI (`12 SBOM files for 12 archives`). Approach chosen (owner decision 2026-12-03, owner agreed; amendment, status stays Accepted): signed SPDX SBOMs by `cosign attest` per platform digest (14 attestations: 7 images, linux/amd64 and linux/arm64; 12 and 6 before the mock image) after the push, with `dockers_v2` `sbom: false` and `--provenance=false`. The signed SBOMs are the cosign ones; any unsigned buildx attestation entries (`unknown/unknown`) that a real publish might still add are ignored by the smoke test. Still UNVERIFIED: the syft `registry:` scheme, its flags and `--platform`; that syft reads the ghcr credentials from `docker login`; the format of the `imagetools` manifest listing; the keyless flags of `cosign attest` and `cosign verify-attestation`; whether attestations on platform digests resolve through ghcr; whether `--provenance=false` is accepted by `dockers_v2` `flags`. Nothing of this ran.
2. The arguments of `cosign sign` (by image digest) and `cosign sign-blob --bundle` in workflow steps, and the verify command in the smoke test. Amended 2026-12-03 with the owner's OK: signing runs in workflow steps after the push, not in GoReleaser `signs`/`docker_signs`, so every signature is made by digest. Plan task R8.2.
3. The exact GHCR login step next to `goreleaser-action` (`docker/login-action` with `GITHUB_TOKEN` is assumed). Plan task R8.3.
4. (Resolved 2026-12-03, R8.4.) A directory works in `extra_files`; see decision 17.
5. (Resolved 2026-12-03, R8.5.) `dockers_v2` passes `build_args`, so one Dockerfile with `ARG APP` serves the single-binary images; see decision 16.
6. Whether build provenance attestation needs the permission `attestations: write` in addition to the three of owner decision 7. Plan task R8.6.
7. Whether deleting old package versions with `actions/delete-package-versions` can remove the untagged per-architecture manifests of a tagged multi-architecture image. Plan task R8.7; the retention job is not switched on before this is answered.
8. (Settled in R1.) R1 was written from decision 12 with an earlier draft as reference only; no statement here depends on that draft.

## Open

Listed with a recommendation in the plan, section "Open questions for the owner".

## Verification

Nothing is built. This ADR is implemented when the acceptance criteria of slices R1 to R6 of the plan pass, and for decision 22 those of slice R7a.
