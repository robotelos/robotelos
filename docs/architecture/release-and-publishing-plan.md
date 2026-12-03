# Releases, snapshots and local installation: plan and task list

> Status: PLAN | 2026-12-03 | In progress: R1, R2, R3 done; R4 to R8 not started. The statements about the code were read at `main` `418aca1` on 2026-12-02, not run. Decision: [ADR 0037](../adr/0037-release-versioning-and-publishing.md) (Accepted on 2026-12-03: the owner agreed that its decisions 11 and 13 to 23 stand as written; decisions 1 to 10 and 12 were agreed before).

Goal: someone outside the team starts and uses Robotelos locally from published artifacts only, in three ways: the downloaded CLI, `docker compose` with published images, and `helm install` on kind from the OCI charts. Releases come from `vX.Y.Z` tags; every commit on `main` gives a snapshot.

The decisions, the version formats and the artifact list are in ADR 0037 and are not repeated here. This document is the order of work.

## Status

| Slice | What | Size | Needs | State |
|---|---|---|---|---|
| R1 | Version package, `--version` on every binary, `robotelos version` | M | ADR decision 12 (agreed) | done (gate run in the R3 acceptance; coverage floor 91.4%) |
| R2 | One version computation for Make, scripts and CI; stamped local builds | S | R1 | done |
| R3 | GoReleaser configuration, copy-only Dockerfiles, snapshot build in CI, nothing published | L | R1, R2, spikes R8.1, R8.4, R8.5 | done (R3.1 to R3.9; the CI job ran, see R3.7) |
| R4 | Charts on per-binary images with tags from `appVersion`; chart packaging dry run | M | R3; ADR decisions 16 to 18 (agreed 2026-12-03) | not started |
| R5 | `snapshot.yml`, `release.yml`, UI image, chart push, signing, provenance, retention; tags `v0.1.0-rc.1`, `v0.1.0` | L | R3, R4, spikes R8.2, R8.3, R8.6, R8.7 | not started |
| R6 | Quickstart (three paths) and a smoke test that fails the workflow | M | R5.1 to R5.6 | not started |
| R7a | The CLI links no server code; `dev up` starts the server binaries | L | R1, R3; design check | not started |
| R7b | Local installation with several fleets, no Kubernetes | L | R7a; design check | not started |
| R8 | Verification spikes for what the research left open | S each | see the table in R8 | not started |

Order: R1, R2, R8.1 + R8.4 + R8.5, R3, R4, R5.1 to R5.6 (snapshots), R6, R5.7 onward (first tags), R7a, R7b. R7a may run in parallel with R4 to R6; whether it must land before `v0.1.0` is open question 1.

Update the State column and tick the checkboxes in the same change that finishes a task. Add the commit or pull request after a finished task id.

## Definition of done per slice

Every slice is done when all of these hold. They restate `AGENTS.md`; where they differ, `AGENTS.md` is right.

1. Its acceptance criteria pass, and the verification commands were run and are quoted in the close-out with their results.
2. Tasks marked **test-first** have a test that was seen failing before the code existed. The close-out names the test and reports the coverage of each new package.
3. `make check` passes, or, for a change that touches no shared code, `go vet` and the tests of the touched packages pass and the CI result is cited (`AGENTS.md`, "Commands"). A slice that changes the Makefile, the gate or shared packages (R1, R2, R3) runs the full gate.
4. No floor in `.testcoverage.yml` is lowered and no exclusion is added. A new package reaches the package floor (50) with tests that assert behaviour.
5. New Go and proto files carry the SPDX header (`pwsh scripts/license-headers.ps1`); other new files are covered by `REUSE.toml` or carry a header (`reuse lint`). New workflow, script and Dockerfile files carry the header as the existing ones do.
6. A new dependency has a license on the list in `scripts/dependency-licenses.ps1`. Build tools (GoReleaser, cosign, syft, Helm) are not linked and are pinned by version in the workflow.
7. `internal/architecture` and Depguard pass; a new boundary gets a test there.
8. The review pass is done by the project's `reviewer` agent against the complete diff, read-only; every finding has a disposition in the close-out. Documentation-only tasks may be reviewed by the implementer.
9. This document, `docs/README.md`, the banner of any document that became untrue, and `AGENTS.md` (when a command changed) are updated in the same change.
10. No credential, token or key is committed or printed. Workflows use `GITHUB_TOKEN` and OIDC only.

## R1. Version package and `--version`

**Goal.** Every binary can say which build it is, and says the same in its log and its telemetry.

**Why.** Nothing reports a version today, and three private functions disagree on the fallback (`"dev"` and `"devel"`; ADR 0037, "Context"). Everything later (image tags, chart versions, the smoke test) checks against this.

**Size** M. **Depends on** ADR decision 12 (agreed by the owner). **Test-first:** R1.1, R1.2, R1.3, R1.5, R1.6.

- [x] R1.1 Create `internal/version` (standard library only): variables `Version`, `Commit`, `TreeState`, `Date`; `Info` with lower-camel JSON tags (`version`, `commit`, `treeState`, `buildDate`, `goVersion`, `platform`); `Get()` with an injected build-info reader in tests; `String(name)`; `HandleFlag(name, args, w)`; `Attrs()` for the startup log line. Precedence: linker value, then build info (`""` and `(devel)` count as unset), then `dev`; a leading `v` is removed. Tests first; coverage 100%.
- [x] R1.2 Stamp test (`internal/version/stamp_test.go`): build the six real `cmd/*` binaries with `-buildvcs=false -ldflags -X ...` into a temporary directory, run each with `--version` in a minimal environment and compare the line; for the CLI also `version -o json`. A `main` in a temporary directory cannot import internal packages, so real binaries are built. Skipped with `-short`. It also tests R1.4.
- [x] R1.3 Architecture test in `internal/architecture`: `internal/version` imports the standard library only.
- [x] R1.4 Call `version.HandleFlag` first in the six `cmd/*/main.go`. The compatibility entry points under `runtime/cmd` and `operator/cmd` stay as they are. `runtime/cmd/migrate` gets no `--version` in R1 (deferred).
- [x] R1.5 Replace the five private version functions (`runtime/app/controlplane`, `runtime/app/dataplane`, `runtime/app/cli`, `operator/app/fleetagent`, and `toolVersion()` in `runtime/internal/trials`) with `version.Get().Version`. All five servers (control plane, data plane, fleet agent, operator, MCP server) log one line at start with `version` and `commit`; the operator logs it before it looks for a Kubernetes configuration. A test per application checks the line.
- [x] R1.6 `robotelos version [-o text|json]` in `runtime/app/cli`, with the existing `outputFlag` and `validateOutput`. Tests for both formats and for an unknown format. Update `runtime/app/cli/README.md`.
- [x] R1.7 The MCP server reports the build version in `serverInfo` of `initialize` instead of the literal `"v1"` (`runtime/internal/mcpapi/mcpapi.go`). Check first whether a client or a test depends on `"v1"`. No client or test depended on `"v1"`.
- [x] R1.8 Coverage of `internal/version`: 100% (reported at the R1 close-out); the full coverage run passed at 91.4% (floor 75%).

Parity (ADR decision 23):

| Capability | CLI | MCP | UI |
|---|---|---|---|
| Build of the client itself | `robotelos version [-o json]` (R1.6) | `serverInfo.version` at `initialize` (R1.7) | version in the page footer, from the image build (R5.4) |
| Version of the control plane the client talks to | not in this plan | not in this plan | not in this plan |

**Acceptance.**

- `go build -o dist/x ./cmd/robotelos-control-plane && dist/x --version` prints one line that starts with `robotelos-control-plane ` and exits 0 with no environment set.
- The same for the other five binaries.
- `go build -ldflags "-X github.com/robotelos/robotelos/internal/version.Version=9.9.9" -o dist/r ./cmd/robotelos && dist/r version -o json` prints `"version": "9.9.9"`.
- A server started with a valid configuration logs `version` and `commit` once.

**Verification.** `go test ./internal/version ./internal/architecture ./runtime/app/... ./operator/app/...`, `go vet ./...`, `make check`.

**Risks.** `HandleFlag` runs before the operator's flag set and before Cobra: keep it to the sole argument. The MCP `serverInfo` change may be visible to clients (R1.7 checks).

## R2. One version computation

**Goal.** `make binaries` and every workflow stamp the same version for the same commit, and the rule of ADR decision 14 exists once, with tests.

**Why.** Two implementations (a shell function in a workflow and a PowerShell twin) drift. The rule has edge cases: no tag, a release candidate as the base, a dirty tree, `+` in image and chart tags, when `latest` moves.

**Size** S. **Depends on** R1. **Test-first:** R2.1.

- [x] R2.1 A small Go program under `scripts/buildversion` (as `scripts/coveragegate` is one). The pure function `Compute(Facts)` takes the raw answers of git: `describe --tags --match 'v*' --long` (or "no tag"), `rev-parse --is-shallow-repository`, `rev-list --count HEAD`, whether `status --porcelain` is empty, the full commit SHA, the commit time and the branch; a wrapper collects them. Output is `VERSION`, `COMMIT` (the full 40-character SHA), `TREE_STATE`, `DATE` (commit time, UTC, RFC 3339 with `Z`), `IMAGE_TAGS`, `CHART_VERSION`, `CHART_OCI_TAG` (`+` written as `_`), `IS_STABLE`, `IS_PUBLISHABLE` as `KEY=value` lines; `-field KEY` prints one value (an unknown key exits non-zero), `-format make` prints one line for Make, `-branch NAME` sets the branch for the image tag `main` (default: the current branch; `main` only for the branch `main` on a commit that is not a tag). The short SHA is fixed at 7 characters. A dirty tree gets `.dirty` in the build metadata (`0.1.0+dirty`, `0.0.0-dev.12+abc1234.dirty`) and is never publishable: `IMAGE_TAGS` and `CHART_VERSION` are empty and `IS_PUBLISHABLE=false`. Errors go to stderr. Table tests cover every row of the ADR's version table, a tag that is not Semantic Versioning (refused), `latest` and `X.Y` only for a stable tag, and the wrapper runs against temporary git repositories (no tag, stable tag, rc tag, commits after a tag, dirty, detached HEAD, shallow clone).
- [x] R2.2 Makefile: `VERSION`, `COMMIT`, `TREE_STATE`, `DATE` and `LDFLAGS` come from the program, computed once per make run and lazily (`BUILDVERSION_OUT`), so a target that does not use them calls no git. `.SHELLSTATUS` is checked right after the call; a failure stops make with an error that points at the program's message on stderr. `binary-%` passes `-ldflags "$(LDFLAGS)"`; `make version` prints the values. `IMAGE_TAG` keeps its default `dev`. `scripts/buildversion/make_test.go` counts `git describe` calls through a wrapper `git` on `PATH` (one per run, none for `make -n vet`) and checks that a shallow clone fails `make binary-robotelos` with the `fetch-depth: 0` message.
- [x] R2.3 `scripts/check.ps1` has a `binaries` step (part of `check`) that builds the six `cmd/*` binaries into `dist/` with the same `-ldflags` from `go run ./scripts/buildversion -field ...`, checking `$LASTEXITCODE` after every call.
- [x] R2.4 CI (`ci.yml`, job `test`): `fetch-depth: 0`, `make binary-robotelos`, assert that `dist/robotelos --version` starts with `robotelos <VERSION of make version> `.
- [x] R2.5 `AGENTS.md`, "Commands": `make version` and the note that a build without Make reports the fallback of `debug.ReadBuildInfo`.

**Acceptance.** On a clean checkout of `main` with no tag, `make version` prints `VERSION=0.0.0-dev.<count>+<short commit>`. After `git tag v0.1.0` on that commit (locally, not pushed) it prints `VERSION=0.1.0` and `IMAGE_TAGS=0.1.0 0.1 latest sha-<short commit>`. With an uncommitted change the version ends in `.dirty`. `dist/robotelos --version` after `make binaries` shows the same version.

**Verification.** `go test ./scripts/buildversion`, `make version`, `make binaries`, the CI step.

**Risks.** A shallow clone has no tags: the program must fail with a message that says `fetch-depth: 0`, not print `0.0.0`. `internal/architecture` treats every `main` package except `scripts/coveragegate` as a release binary for two link checks; a standard-library-only program passes them.

## R3. GoReleaser and copy-only images, nothing published

**Goal.** One command builds every binary once, every archive, and every Go image for both architectures, from prebuilt binaries. CI runs it on each pull request and publishes nothing.

**Why.** It is the build of ADR decisions 6, 7, 15 and 16. Doing it without publishing first separates "does the build work" from "does publishing work".

**Size** L. **Depends on** R1, R2; spikes R8.1, R8.4, R8.5 are its first tasks. **Test-first:** R3.6.

- [x] R3.1 Spikes R8.1, R8.4, R8.5 (see R8). Their results fix the shape of R3.3 to R3.5: one `Dockerfile` with `ARG APP` for the five single-binary images, one `Dockerfile.migrate` for `robotelos-migrate`; `build_args` and directory `extra_files` work; the snapshot version comes from `snapshot.version_template: "{{ .Env.VERSION }}"`; the image tags come only from four environment slots, `{{ .Env.IMAGE_TAG_1 }}` to `{{ .Env.IMAGE_TAG_4 }}`, which `make release-snapshot` fills from `IMAGE_TAGS` (a `+` is invalid in an image tag, and a tag that renders empty is dropped; there is no `replace .Version` template). Details in the R8 table. R8.1 is fully answered by the CI log (see R8.1).
- [x] R3.2 `.goreleaser.yaml` (`version: 2`): one build per binary with `CGO_ENABLED=0`, `-trimpath`, the linker flags of R1, `mod_timestamp` from the commit time; targets as in the ADR's artifact table (`robotelos-operator` linux only); the build of `runtime/cmd/migrate` with the binary name `robotelos-migrate`. Two archives (CLI, server), `checksums.txt`, SBOMs (the `sboms` block is configured; the archive SBOMs are proven in CI, `12 SBOM files for 12 archives`, see R3.7; image SBOMs are not: the config has none, and snapshot mode adds no attestation, while ADR decision 21 requires both). `release.draft: true`, `prerelease: auto`, release notes generated by GitHub so that `.github/release.yml` applies. The snapshot version comes from the environment variable that the R2 program sets, not from a second template. Note: GoReleaser builds `robotelos-migrate` from `runtime/cmd/migrate`; `Makefile` `APP_BINARIES` and `scripts/check.ps1` are not changed in R3.
- [x] R3.3 `deploy/release/Dockerfile` (one file with `ARG APP` for the five single-binary images, by R8.5) and `deploy/release/Dockerfile.migrate` (the `robotelos-migrate` image carries `/migrations/app`, `/migrations/control`, `/migrations/data`, by R8.4): pinned distroless base by digest, `ARG TARGETPLATFORM`, `COPY`, licenses, `USER nonroot:nonroot`, `ENTRYPOINT`. No `EXPOSE` and no `ENV` are kept: the charts set the environment.
- [x] R3.4 Third-party licenses: a `before` hook runs `go-licenses save --force` once per binary (the pinned version of `license.yml`) into `build/licenses/<app>/` (gitignored by `/build/`, anchored so that `apps/console/build/` and `site/content/docs/build/` stay unaffected; outside `dist/` because a hook that writes into `dist/` fails the run, R8.5). The hook also copies the repository `LICENSE` to `build/licenses/<app>/LICENSE` (today's images ship `/licenses/LICENSE`). The hook deletes `build/licenses/<app>/` first, because nothing else clears it and stale texts of dropped dependencies must not reach images or archives. The texts go into the archives (`files`) and into the images (`extra_files` of the directory, R8.4).
  - **Build-context contract (R3.3 to R3.5).** GoReleaser lays the context out as `linux/<arch>/<binary>` plus the `extra_files` paths relative to the repository. `deploy/release/Dockerfile` does `COPY $TARGETPLATFORM/$APP /usr/local/bin/app` and `COPY build/licenses/$APP/ /licenses/`; its `ENTRYPOINT` is the fixed `/usr/local/bin/app`. `deploy/release/Dockerfile.migrate` copies `db/migrations`, `db/control/migrations` and `db/data/migrations` to `/migrations/app`, `/migrations/control` and `/migrations/data` (each listed in `extra_files`; no staging hook) and the licenses of `robotelos-migrate`.
- [x] R3.5 `dockers_v2` entries for the six Go images (`robotelos-control-plane`, `robotelos-data-plane`, `robotelos-fleet-agent`, `robotelos-operator`, `robotelos-mcp-server`, `robotelos-migrate`; the CLI has no image) with the labels of ADR decision 14. Image tags come from the R2 program. No push in this slice.
- [x] R3.6 Test that the release Dockerfiles contain no compiler: no `FROM golang`, no `go build`, no `RUN` at all. Done as `internal/architecture/release_dockerfile_test.go`. The rule is an allowlist of instructions (`FROM`, `ARG`, `COPY`, `USER`, `ENTRYPOINT`, `LABEL`), not a list of forbidden ones; `FROM` must be `<image>@sha256:<64 hex>`, `COPY --from`, `go build`, and a `# syntax=` directive are refused.
- [x] R3.7 The job runs and passes in CI (facts below; other jobs of the same run failed, so the run is not green). CI job `release-build` in `ci.yml` (added to the `needs` of `ready`): install the pinned GoReleaser (v2.20.3, `goreleaser/goreleaser-action@v7.3.0`, `install-only`), buildx (`docker/setup-buildx-action@v4.4.1`), syft (`anchore/sbom-action/download-syft@v0.24.4` with `syft-version: v1.57.2`) and go-licenses (v2.0.1, as `license.yml`); action pins use the version-tag form of `ci.yml`, not commit hashes (R5 pins by commit where `packages: write` exists); a step that records `/proc/sys/fs/binfmt_misc` and `docker buildx inspect --bootstrap`; `make release-check` (`goreleaser check`, same environment as the snapshot through the shared Makefile variable `RELEASE_ENV`); `make release-snapshot`, which runs `scripts/release-verify.sh` (for each image and each architecture `docker image inspect`; for amd64 `--version` equals the computed version; the archive binary equals the image binary; the CLI archive reports the version). `release-verify.sh` also counts the SBOMs when `RELEASE_REQUIRE_SBOM=1`, which `make release-snapshot` sets when syft is on PATH: with `sboms: artifacts: archive` GoReleaser writes one `<archive>.sbom.json` per archive, so the number of `*.tar.gz` and `*.zip` files in `dist/` must equal the number of `*.sbom.json` files and not be zero. That check lives in the script, not the workflow, so that a local run with syft and the CI run assert the same. Permissions `contents: read`, no secrets, no registry login, no upload.
  - **CI facts (logged).** PR run 47064386669 on merge commit 31af28a (version built `0.0.0-dev.17+31af28a`), attempt 1: job `release build (snapshot)` succeeded, 08:12:04Z to 08:22:57Z, about 11 minutes, over the five-minute limit set here (the reason for the path gate below). `release-verify.sh` printed "all checks passed" and `12 SBOM files for 12 archives`. The same attempt was not green: `voice gateway` failed in `voice/speaches` (`TestSynthesisAsksForRawPCMAndStreamsWholeSamples`) and `coverage floors` failed in `voice/agent` (`TestFinishedAndFailedJobsAreReported`). Attempt 2 (about 09:13Z): `voice gateway` failed again, in `voice/agent` (`TestMaxJobsRejectsTheNext`: "the agent did not run", 3.00s), and `coverage floors` failed again. This branch does not touch those voice packages, and a run of the same workflow on `main` had `voice gateway` green. Recorded as unresolved flakiness; to report to the owner.
  - Runs on pull requests and pushes to `main`. A path gate inside the job (first step, `scripts/release-gate.sh`) builds only when a push to `main` happens or the pull request changes build files (list in the script); the job always runs, so `ready` is unchanged and never sees `skipped`. A change of the build set is also checked on every run by a cheap cross-build step in the `test` job (`scripts/release-crossbuild.sh`: reads `.goreleaser.yaml` and runs one `go build` per system and architecture over all its main packages, without linking; 38 builds, measured 52 s warm on Windows, not measured in CI), plus `make release-gate-test` for the gate. Both are written, not yet run in CI.
  - R8.1 is answered (see the R8 table). In snapshot mode `dockers_v2` adds no SBOM attestation (only a publish does). This job proves the archive SBOMs only; image SBOMs stay unverified until R5.
  - Static checks done: actionlint v1.7.12 on `ci.yml` without findings; `make release-check` passes locally. ShellCheck was not available.
- [x] R3.8 `make release-snapshot` runs the same locally. `dist/` is already ignored by git; `/build/` is added to `.gitignore` in R3. The local snapshot on a dirty tree has no image tags from R2 (ADR decision 14), so the Makefile target, and only it, sets a fallback tag (`VERSION` with `+` replaced by `-`). `APP_BINARIES` in the `Makefile` and `scripts/check.ps1` are not changed in R3; GoReleaser builds `robotelos-migrate` itself.
- [x] R3.9 `.github/dependabot.yml`: add `/deploy/release` to the docker directories.

**Result of the local snapshot (W3, 2026-12-03; Windows 11, Docker Desktop 29.8.2, GoReleaser v2.20.3, git bash, GNU Make 4.4.1).** Files: `.goreleaser.yaml`, `scripts/release-licenses.sh` (the before hook), `scripts/release-verify.sh`, and the Makefile target `release-snapshot`. `goreleaser check` passes. `make release-snapshot` ended without error and `scripts/release-verify.sh` printed "all checks passed" in three states, each in about 3 minutes (the build of 38 binaries takes 2 of them):

| State | `VERSION` | Local image tags (each with `-amd64` and `-arm64`) |
|---|---|---|
| Dirty tree (the worktree), IMAGE_TAGS empty, fallback of the Makefile | `0.0.0-dev.15+7d4498c.dirty` | `0.0.0-dev.15-7d4498c.dirty` (one tag) |
| Clean, untagged commit (throwaway clone) | `0.0.0-dev.16+30866e6` | `sha-30866e6`, `0.0.0-dev.16-30866e6` |
| Clean, tag `v0.1.0` (the same clone) | `0.1.0` | `0.1.0`, `0.1`, `latest`, `sha-30866e6` |

The checks: `checksums.txt` exists; `docker image inspect` gives the right architecture for six images and both architectures; `--version` of the six amd64 images contains the version; the sha256 of `/usr/local/bin/app` in the control-plane amd64 image equals `robotelos-control-plane` in `robotelos-server_<version>_linux_amd64.tar.gz`; the CLI archive of the host (`windows_amd64.zip` here) unpacks and `robotelos version` prints the version. Only the first image tag is inspected by the script; the presence of the other tags was read from the GoReleaser output. The six images carry the labels of decision 14 (read on `robotelos-migrate`); the migrate image holds 28, 52 and 7 migration files in `/migrations/app`, `/migrations/control`, `/migrations/data`. Findings: `strip_parent: true` on a glob flattens the license tree and drops duplicates, so the archives list the directory `build/licenses/<app>/third-party` as `src` with a `dst`; `allow_different_binary_count` was not needed; `docker cp` and `docker run` need `MSYS_NO_PATHCONV=1` under git bash.

Not verified locally (the CI run answered the first two, see R3.7 and R8.1): arm64 without QEMU (Docker Desktop has binfmt; the arm64 images were inspected, not run); the `sboms` block (syft is not installed here, the run used `--skip=sbom`; CI proved the archive SBOMs, not image SBOMs); the archives of other systems than the host (built, not unpacked or run); any push, signing or draft release; the other three image tags of a stable run beyond their presence in the output; the `go-licenses` text for platforms other than linux amd64.

**Acceptance.**

- `goreleaser check` passes.
- `goreleaser release --snapshot --clean` on a Linux machine with Docker ends without error and without network pushes; `dist/` holds six CLI archives (three systems, two architectures), the server archives, `checksums.txt` and SBOMs.
- `docker run --rm ghcr.io/robotelos/robotelos-control-plane:<snapshot tag>-amd64 --version` prints the snapshot version. The local tag form (seen in R8.1) is `<tag>-<arch>`, for example `...:0.0.0-dev.14-fe2b3ee-amd64`; the tag has `-` where the version has `+`.
- The sha256 of `robotelos-control-plane` inside the amd64 image equals the one in the linux amd64 server archive.
- No Dockerfile under `deploy/release` runs a command.

**Verification.** The CI job; locally `make release-snapshot` on Linux or WSL. Not verified on Windows without WSL.

**Risks.** R8.1 failing (emulation needed) did not happen, see R8.1; had it: then arm64 images are built on an arm64 runner, or the release Dockerfile stays copy-only and `docker buildx` is called by the workflow instead of `dockers_v2`. The job adds minutes to every pull request: measure it, and restrict it to changes of the build files if it exceeds five minutes. `go-licenses` output differs per platform when build tags differ: generate it for linux amd64 and state that.

## R4. Charts on published images

**Goal.** `helm template` of both charts with default values names `ghcr.io/robotelos/<image>:<appVersion>`, and the local kind installation still works from locally built images.

**Why.** Today the charts name images that exist only after `scripts/k8s-install.sh` built and loaded them (`robotelos-runtime:dev`, `robotelos-ui:dev`, `...:e2e`), and `appVersion` is `"dev"`.

**Size** M. **Depends on** R3; ADR decisions 16 to 18 (agreed by the owner on 2026-12-03). **Test-first:** R4.1 (the assertions in `scripts/helm-check.sh` are written first and seen failing).

- [ ] R4.1 `scripts/helm-check.sh`: assert that the default render of both charts contains only images under `ghcr.io/robotelos/` (plus the pinned third-party images), no tag `dev`, `e2e` or `latest`, and that `--set image.registry=example.test/mirror` moves every Robotelos image.
- [ ] R4.2 Values and a helper template in both charts: `image.registry` (default `ghcr.io/robotelos`), per component `repository`, `tag` (empty means `.Chart.AppVersion`), optional `digest`, `imagePullSecrets`. Replace `images.runtime` and the `command: [/controlplane]`, `[/dataplane]`, `[/mcp]`, `[/migrate]` overrides with one image per container. The release images have the fixed entrypoint `/usr/local/bin/app` (R3.3), so every override that names a binary path must go: `robotelos-control/templates/controlplane.yaml` lines 50 (`/migrate`) and 75 (`/controlplane`), `robotelos-control/templates/mcp.yaml` line 64 (`/mcp`), `robotelos-data/templates/fleet-agent.yaml` line 60 and `gateway.yaml` line 61 (`/migrate`), `engine.yaml` line 42 and `gateway.yaml` line 89 (`/dataplane`). The `sh -c` and `pg_isready` commands stay. Line numbers are those of 2026-12-03; grep `command:` again.
- [ ] R4.3 (the binary defaults to the relative `db/migrations`, so the charts must set `ROBOTELOS_MIGRATIONS_DIR` to `/migrations/app:/migrations/control` or `/migrations/data` explicitly; they do today) Migration init containers use `robotelos-migrate` (control chart: app and control chains; data chart: the data chain alone for the release store, and for the gateway the chains its init container applies today). Mechanism by R8.4 and ADR decision 17.
- [ ] R4.4 `Chart.yaml` of both charts: placeholder `version` and `appVersion` that are valid Semantic Versioning (`0.0.0-dev`), with a comment that packaging sets both.
- [ ] R4.5 `scripts/k8s-install.sh` and `scripts/k8s-e2e.sh`: a switch between images built locally (through `make release-snapshot`, then `kind load`) and published images of a given version (no build, no load). Default stays local.
- [ ] R4.6 CI: `helm package --version <v> --app-version <v>` for both charts with the R2 values, `helm push` to a registry container started in the job, `helm pull` back, and compare the version (this shows the `+` to `_` rule on a real registry). Nothing goes to GHCR.
- [ ] R4.7 Correct `ghcr.io/robotelos-ai/...` in `deploy/harness/k8s/harness.yaml`, or mark the file as not released, by open question 4.
- [ ] R4.8 Delete `deploy/runtime/Dockerfile` and `deploy/gateway/Dockerfile` once `grep` finds no reference (scripts, `dependabot.yml`, documents). Keep `deploy/app/Dockerfile` only if `make image-%` still needs it; otherwise point `make images` at the release path and delete it too.
- [ ] R4.9 Update `deploy/helm/README.md` ("Independent application images", the values named there) and the banner of any document that names the combined image.

**Acceptance.** `make helm-check` passes with the new assertions. `make k8s-install-up && make k8s-install-verify` pass with locally built per-binary images. `helm package` of both charts with a snapshot version and `helm push` to the job's registry succeed, and `helm pull --version <snapshot version>` returns the chart.

**Verification.** `make helm-check`, `make k8s-install-up`, `make k8s-install-verify`, `make test-k8s-install`, the CI job.

**Risks.** The kind installation is not part of CI today (`deploy/helm/README.md`, "Limits"), so a chart regression shows only when someone runs it: R6 puts it into a workflow. The migrate image for the data chart with `gateway.enabled` needs two chains in one database; the existing path list (`/migrations/engine:/migrations/control`) must keep working.

## R5. Publishing workflows and the first tags

**Goal.** A push to `main` publishes snapshot images and charts. One click on the manual release job (or a pushed `v*` tag) publishes a signed release. `v0.1.0-rc.1` and then `v0.1.0` exist.

**Why.** Snapshots come first on purpose: they exercise login, push, manifests and chart push on every merge, before a tag depends on them.

**Size** L. **Depends on** R3, R4; spikes R8.2, R8.3, R8.6, R8.7. **Test-first:** none (workflows); each workflow is first run from a pull request that changes it, as `flake.yml` does, with pushing disabled.

- [ ] R5.1 (environment `release` and the immutable-tags ruleset done 2026-12-03, see MAINTAINERS.md; the Actions app cannot be a bypass actor, so tag creation stays open; package visibility, Actions package permission still open) Owner, once: confirm that Actions may write packages in the organization; after the first push set each package to public and link it to the repository; add a tag rule that restricts `v*` to maintainers, with the GitHub Actions app as a bypass actor so that the manual release job can create the tag; create the protected environment `release` with the maintainers as required reviewers.
- [x] R5.2 **Decided (W7a): require successful runs, not `workflow_call`.** `release.yml`, job `gate`, requires for the head SHA a completed successful run of `ci.yml` and of `license.yml` (`gh run list --workflow <file> --branch main --event push --commit "$GITHUB_SHA"`; the newest completed run must have `conclusion` `success`; none or `cancelled` fails closed with the message how to re-run). Why not `workflow_call`: `ci.yml` has `concurrency: group: ci-${{ github.ref }}` with `cancel-in-progress` off for pushes; a called `ci.yml` in a release run on `refs/heads/main` would, by the reading of the concurrency blocks (not run), share the group `ci-refs/heads/main` with the push run of the same commit and wait behind it, or replace a pending run, so the release would be coupled to the push run's fate; `license.yml` has `cancel-in-progress: true` on the same ref and would be cancelled by, or cancel, the push run; both would run twice (about ten minutes of Docker tests); and every change of the trigger block of two workflows would have to keep the callable shape correct. Requiring the existing run asks for the same fact (the commit is green) with no second run. Cost: an old commit may have only a cancelled `license.yml` run (it cancels in-progress runs); that fails closed and is fixed by re-running it or pushing again (documented in `MAINTAINERS.md`). The runs of the events `push` on `main` only count, because `ci.yml` and `license.yml` run on `push` to `main`.
- [ ] R5.3 **Not built (W7b1 does not cover it).** `snapshot.yml`: on push to `main`, a nightly `schedule`, and `workflow_dispatch`. Permissions `contents: read`, `packages: write`, `id-token: write`. Steps: checkout with `fetch-depth: 0`; R2 program; buildx, cosign, syft; GHCR login (R8.3); `goreleaser release --snapshot --clean`; push each per-architecture image and join them into the tags `main`, `sha-<short>`, `<snapshot version with ->` (`docker buildx imagetools create`); sign each digest. Archives are uploaded as workflow artifacts. **Constraint from W7b1:** `scripts/buildversion` (compute.go) still emits `sha-<short>` and, for a tagged commit, `X.Y` and `latest` and the version tag; `scripts/release-env.sh snapshot` passes them through. A snapshot run on a tagged `main` head must therefore NOT push `latest` or the version tag (a snapshot is not a release); a release image carries only the exact version tag and no sha tag (`release-env.sh release`).
- [ ] R5.4 UI image in both workflows: `docker/build-push-action` with `ui/Dockerfile`, linux amd64 and arm64, the same tags and labels as the Go images, the version passed as a build argument and shown in the page footer. Decide between emulation and a native arm64 runner by measured build time.
- [ ] R5.5 Charts in both workflows: `helm package` with the R2 version, `helm push oci://ghcr.io/robotelos/charts`, `cosign sign` of the pushed digest.
- [ ] R5.6 Build provenance for images and archives (R8.6 settles the permission).
- [ ] R5.0 **Open, found in R3 review:** `.goreleaser.yaml` lists four tags (`IMAGE_TAG_1` to `IMAGE_TAG_4`) for every image, so a run without `--snapshot` pushes `X.Y` and `latest` together with the version tag. That conflicts with ADR decision 19 (`latest` moves only after the smoke test). R5 must give the push run only the version tag (the R5.7 text "version tags only" is the requirement, the R3 configuration does not yet meet it) and move `X.Y` and `latest` after the smoke test (`docker buildx imagetools create`). **Partly done (W7b1):** `scripts/release-env.sh release <version>` now exports only the exact version as `IMAGE_TAG_1` and empty `IMAGE_TAG_2` to `IMAGE_TAG_4` (no sha tag: an rc and its final release can share a commit and would overwrite it; the commit is in the image labels). Closed by R5.14 (W7b2b built, never run): the promote step that adds `X.Y` and `latest` after the smoke test.
- [ ] R5.7 **Partly built (W7a):** `.github/workflows/release.yml` has the triggers `workflow_dispatch` (`version`, `dry_run`) and `pull_request` (path-gated), the job `dryrun` (snapshot build, no `release` environment, `contents: read`) and the job `gate` (dispatch only: branch main, successful `ci` and `license` runs, then, since W7b2a, the jobs `check-environment` and `release`; see R5.13). Tested without the workflow: `scripts/buildversion -tag` and `-newer-than-tags`, `scripts/release-env.sh`, `scripts/release-preflight.sh` (`make release-scripts-test`). Built after that (W7b2a, see R5.13): the `release` environment job, preflight in the workflow, the tag, `goreleaser release`, signing, provenance. Built after that (W7b2b, see R5.14): the jobs `smoke` and `promote` (publishing). NOT built: the tag-push trigger, the UI image and the charts. Original text: - [ ] R5.7 `release.yml` with two triggers that run the same steps (ADR decision 2): `workflow_dispatch` with the inputs `version` (for example `0.1.0` or `0.1.0-rc.1`) and `dry_run`, and push of tags `v*`. In the manual job: validate that `version` is Semantic Versioning and higher than the latest tag, that the commit is on `main`, and that `ci` passed on it; run the gate (R5.2); wait for the approval of the protected `release` environment; only then create and push the annotated tag `v<version>` (a failed later step leaves the tag, and the next version is used; a published version is never overwritten). With `dry_run` skip the tag and run `goreleaser release --snapshot --clean`, publishing nothing. A tag pushed with `GITHUB_TOKEN` starts no other workflow, so everything runs in this one run. In the tag-push path: refuse a tag that is not Semantic Versioning or whose commit is not on `main`. Run the gate (R5.2). Then `goreleaser release --clean` (archives, checksums, SBOMs, draft GitHub Release, the six Go images with version tags only, signatures by R8.2), the UI image, the charts with the `.tgz` attached to the release, provenance. Then the smoke test of R6. Then, only if it passed: publish the draft, and for a stable version move `latest` and `X.Y`.
- [ ] R5.8 `retention.yml`: scheduled; deletes snapshot image and chart versions older than 30 days; never a version tag, `latest` or `main`. First run in dry-run mode and read the list. Not enabled before R8.7 is answered.
- [ ] R5.9 **Partly done (W7a):** `MAINTAINERS.md` has the section "Releasing": the manual job and the dry run, the gate requirements, the owner's one-time settings of R5.1 as a checklist, and the W7b notes, each marked not built yet. **Update (W7b2b):** `MAINTAINERS.md` now also says that a real run ends published, what to do when the smoke test fails (read the log; the tag and draft stay; `gh release delete v<version> --yes` without `--cleanup-tag`; release the next version), the identity regexp and the deviation of R6.4. Still open: how to verify a release by hand (R5.10) and the tag-push path. Original text: - [ ] R5.9 Release procedure in `CONTRIBUTING.md` or `MAINTAINERS.md`: how to start the release (the manual job, or a pushed tag), what the workflow does, how to verify, what to do when the smoke test fails (delete the draft, fix, tag the next version; a published version is never overwritten).
- [ ] R5.10 Tag `v0.1.0-rc.1`. Check every row of the ADR's artifact table by hand once: download, checksum, `cosign verify`, `--version`, pull each image for both architectures, `helm pull` both charts. Record the result here.
- [ ] R5.11 Tag `v0.1.0` after the release candidate was used through all three quickstart paths of R6.
- [ ] R5.12 **W7b1 (scripts and tests only, no real release job).** Built and tested (`make release-scripts-test`): `release-env.sh release` (exact version tag only); `release-preflight.sh` with the manual mode and `--tag-push <version>` (peeled tag commit equal locally, on origin and HEAD; ancestor of `origin/main`; newer than all other `v*` tags), the check of all six images (needs `GHCR_AUTHENTICATED=true`, set after the login), the check that no GitHub release, published or draft, exists (needs `RELEASE_TOKEN_CAN_WRITE=true`); `release-digests.sh [--revision <commit>] <version>` (digest lines of the six images, optional label check); and `concurrency` in `release.yml` (group per version, no cancel). **Left out of the v0.1.0 `release.yml` and still open:** the real release job and the tag-push trigger (W7b2), the UI image (R5.4), the charts (R5.5), and the multi-OS smoke job (R6.4). **UNVERIFIED:** what GHCR answers for a package that does not exist yet (the first release); the label check of `release-digests.sh` against a real GoReleaser image; the call `gh api --paginate .../releases` with a real token.
- [ ] R5.13 **W7b2a (built, never run): the real release job in `release.yml`.** Jobs `check-environment` (`scripts/release-check-environment.sh`: the environment `release` needs at least one required reviewer, R5.1 is a hard precondition; any gh error, including 403, fails) and `release` (environment `release`; needs `gate`, `check-environment`, `dryrun`; both run only for `workflow_dispatch` on `refs/heads/main` with `dry_run` off). Order in `release`: tools (the steps of `dryrun` plus `sigstore/cosign-installer`), `docker/login-action`, preflight (`GHCR_AUTHENTICATED`, `RELEASE_TOKEN_CAN_WRITE`), annotated tag pushed with a masked one-time `http.extraheader` (no `--force`), step `start`, `goreleaser release --clean` with `release-env.sh release`, `release-digests.sh --revision`, `cosign sign` per digest, `cosign sign-blob --bundle` of `checksums.txt` uploaded to the draft, `actions/attest-build-provenance` for `checksums.txt` and each image, and a cleanup step (`failure() || cancelled()` after `start`) that runs `scripts/release-delete-draft.sh` (only a draft of this version; re-fetch before `DELETE`, not atomic). The run ends with a DRAFT; nothing publishes it (the smoke test and the publish step are W7b2b, not built; the tag-push trigger is not built). The first real run is the first release candidate `v0.1.0-rc.1`; a failed run costs a version (the tag stays). Still open: R8.2 (cosign arguments), R8.3 (login for GHCR), R8.6 (is `attestations: write` enough), and the image SBOMs (ADR decision 21; the config has none). **UNVERIFIED until that run:** the `cosign sign`, `sign-blob --bundle` and attestation arguments; whether `GITHUB_TOKEN` with `actions: read` can read the environment; the draft lookup and `gh release upload` to a draft; the tag push by header, and whether `git ls-remote origin` in the preflight needs a credential on a private repository (the checkout keeps none). Checked only by `actionlint` v1.7.12 (clean).
- [ ] R5.14 **W7b2b (built, never run): smoke test and publishing in `release.yml`.** The job `release` exports `outputs` `version`, `commit` and `digests` (the six lines of `scripts/release-digests.sh`, written to `$GITHUB_OUTPUT` with a heredoc delimiter that cannot occur in the data). Job `smoke` (needs `release`; same `if`; `contents: write` because drafts are visible only to tokens with push access, `packages: read` and `attestations: read` because signatures and images live in GHCR, private until R5.1; no environment): checkout with `fetch-depth: 0`, GHCR login, cosign, then `bash scripts/release-smoke.sh "$GITHUB_REPOSITORY" "$RELEASE_VERSION" "$RELEASE_COMMIT"` with `IMAGE_DIGESTS`, `GH_TOKEN` and `RELEASE_TOKEN_CAN_WRITE` in `env:`. Job `promote` (needs `release` and `smoke`; `contents: write`, `packages: write`; no environment, the one approval is on `release`; concurrency group `release-promote`, no cancel): the same checkout and login, then `scripts/release-promote.sh` with the same arguments: publishes the draft; a stable version also moves `X.Y` and `latest` (closes the open part of R5.0); a release candidate never. The cleanup of `release` does not run for a failure of `smoke`: the draft and the tag stay for inspection. **UNVERIFIED until the first run:** both jobs and both scripts, the flags of `gh attestation verify`, `docker buildx imagetools create`, whether `contents: write` of the default token sees the draft in `smoke`, and the exact digest output (the final newline is dropped by `$GITHUB_OUTPUT`). Checked only by `actionlint` v1.7.12.

**Acceptance.**

- After a merge to `main`: `docker pull ghcr.io/robotelos/robotelos-control-plane:main` works without login, on amd64 and arm64, and `--version` prints the snapshot version of that commit; `helm pull oci://ghcr.io/robotelos/charts/robotelos-control --version <snapshot version>` works.
- After `v0.1.0-rc.1`: the GitHub Release is marked pre-release and holds the archives, `checksums.txt`, its signature, the SBOMs, both chart archives and the Compose file; `latest` does not exist or did not move; `cosign verify ghcr.io/robotelos/robotelos-control-plane:0.1.0-rc.1 --certificate-identity-regexp '^https://github.com/robotelos/robotelos/\.github/workflows/release\.yml@refs/(tags/v.*|heads/main)$' --certificate-oidc-issuer https://token.actions.githubusercontent.com` succeeds.
- After `v0.1.0`: `latest` and `0.1` point to the digest of `0.1.0`.
- A tag `v0.1.0` pushed on a commit whose gate fails publishes nothing, and neither does the manual job: it creates no tag when the gate or the approval fails.
- The manual job with `dry_run` builds all artifacts, pushes nothing and creates no tag.

**Verification.** The workflow runs themselves; the hand check of R5.10.

**Not verified after W7a.** Everything in `release.yml` ran only through `actionlint` (v1.7.12, clean) before the merge: the job `gate` (the `gh run list --commit` query with `--event push --branch main`, the `jq` selection, the failure messages) and the step `not-built-yet` run only on a manual run from `main`, so the first manual run after the merge is their first real run; the job `dryrun` repeats the steps of `release-build` in `ci.yml`, whose actions are pinned here by commit (resolved with `gh api`) but were not run from this file before the merge (the pull request run proves it only when a file of the gate set changes, and `release.yml` is in the set). Whether `gh run list --commit` finds the runs of a squash-merged commit, whether the Actions app can bypass the tag rule, and the real text of `docker buildx imagetools inspect` for a missing tag on GHCR (`scripts/release-preflight.sh` accepts only `<ref>: not found`, `manifest unknown`, `MANIFEST_UNKNOWN` and `404 Not Found`, and fails on anything else) are unverified; the preflight is tested against a fake `docker` only.

**Risks.** A tag cannot be tested before it is pushed: the release candidate is the test, and a failure costs a version number (`rc.2`), which is acceptable. Snapshot and release share steps and can drift: put the shared steps into one reusable workflow or composite action. Package visibility defaults to private on first push (R5.1). Retention can delete the per-architecture manifests of a kept tag (R8.7). Third-party actions run with `packages: write` and an OIDC token: pin them by commit as `site.yaml` does.

## R6. Quickstart and smoke test

**Goal.** Three documented ways to a running local Robotelos from published artifacts, and a job that goes two of them on every release and every nightly, and fails when one breaks.

**Why.** A release that cannot be installed is found by the first stranger otherwise. The kind installation is not in CI today.

**Size** M. **Depends on** R5.1 to R5.6 (snapshots exist to test against). **Test-first:** R6.4 (the smoke job is written against the snapshot of `main` and seen failing where the quickstart is not yet true).

- [ ] R6.1 Path 1, CLI: download for the platform, verify the checksum and the signature, `robotelos version`. Point to R7 for what `dev up` needs after R7a.
- [ ] R6.2 Path 2, Compose: `deploy/quickstart/docker-compose.yaml` with published images at `${ROBOTELOS_VERSION}`: PostgreSQL, Keycloak with the development realm, the migrate image, the control plane, the data plane (gateway), the UI. Design check first: which secrets and keys the control plane needs at start (OIDC client secret, the conversation token key, the Control API certificate) and how a Compose file creates them without committing one. The file is attached to the release.
- [ ] R6.3 Path 3, kind: `scripts/k8s-install.sh` in published mode (R4.5) with `ROBOTELOS_VERSION`, installing both charts from `oci://ghcr.io/robotelos/charts`.
- [ ] R6.4 **Deviation (W7b2b):** the smoke test built in `release.yml` (job `smoke`, R5.14) does not install the charts on a kind cluster, because the charts are not published yet (R4, R5.5); it checks the draft, signatures, provenance and images only. Not a reusable workflow yet, no multi-OS path 1, no nightly call. Original text: Smoke job (reusable workflow, called by `release.yml` before the draft is published and by the nightly run of `snapshot.yml`): path 1 on linux, macOS and Windows runners (`robotelos version` equals the expected version); `cosign verify` of every image and chart; path 3 on a linux runner followed by `scripts/k8s-install.sh verify`. Path 2 is added when R6.2 exists: `docker compose up --wait`, then an HTTP check of the UI and the control plane.
- [ ] R6.5 `README.md` ("Try the web application locally") and `site/content/docs/getting-started/quickstart.md`: the three paths, with the version pinned in every command. Keep `site/data/maturity.yaml` true.
- [ ] R6.6 Record in this document how long the smoke job takes and what it does not cover.
- [ ] R6.7 Installers (ADR 0037 decision 21; builds on R6.1 and R6.5). `scripts/install.sh` (Linux, macOS) and `scripts/install.ps1` (Windows) download the CLI archive of a version, verify its sha256 against `checksums.txt` always and the cosign bundle when `cosign` is installed (a warning and the enforced checksum when it is not), and install to `~/.local/bin` or `%LOCALAPPDATA%\robotelos\bin` without sudo. Both are attached to every release as `install.sh` and `install.ps1` (`release.extra_files`) and listed in `checksums.txt` (`checksum.extra_files`), so the signed `checksums.txt` covers them. `scripts/release-smoke.sh` requires them: 28 assets (12 archives, 12 SBOMs, `checksums.txt`, its bundle, two installers), each downloaded and checked by `sha256sum -c` and the exact name match in `checksums.txt`; `scripts/release-smoke_test.sh` covers a missing installer asset and an installer missing from `checksums.txt`. `README.md` gets a section "Install the CLI" that says the release does not exist yet. **UNVERIFIED until a real draft:** `release.extra_files` and `checksum.extra_files` (a snapshot skips the release pipe); the installers on macOS and Windows (CI covers Linux only). An installer is not verified by itself: whoever runs `curl | sh` trusts the download; the README shows a verify-first alternative. **Result:**

**Acceptance.** On a machine with only Docker, kind, kubectl and Helm (no Go, no checkout beyond the script), path 3 with a published version ends with `verify` passing and the UI at `http://127.0.0.1:3100`. Breaking the chart on purpose in a branch (a wrong image name) makes the smoke job fail.

**Verification.** The smoke job on the nightly snapshot; one run by hand per path on a clean machine or container, recorded here.

**Risks.** `scripts/k8s-install.sh` needs `go` today (it builds images and derives values): the published mode must not. The kind installation takes about six minutes plus image pulls: nightly and release only, not per push. The development realm has fixed development passwords (`deploy/helm/README.md`): the quickstart says "local only" where it names them.

## R7. Local installation without Kubernetes

Two parts. Both start with a design check agreed with the owner before code; neither is specified to the task level beyond what is listed.

### What exists (read in the code)

| Piece | Where | Note |
|---|---|---|
| Control plane as one binary with the roles `accounts`, `executions`, `reconciler`, `fleets` | `runtime/internal/controlplane/server/roles.go` | The `accounts` role requires an OIDC issuer, client and secret (`server/accounts.go`): an identity provider is needed locally. |
| Fleet coordinator without TLS on a loopback address | `server/fleets.go`, `loadFleetsConfig` | TLS is required for any other address. |
| Fleet agent dials out, never listens | `operator/app/fleetagent` | `ROBOTELOS_FLEET_INSECURE=true` is accepted for a loopback coordinator only. |
| Fleet agent without Kubernetes | `ROBOTELOS_FLEET_PROJECT_POOLS=false` (`operator/app/fleetagent/config.go`) | Release activation and observation stay (ADR 0034). |
| Configuration file per process | `ROBOTELOS_FLEET_CONFIG_FILE`, `..._CONTROLPLANE_CONFIG_FILE`, `..._GATEWAY_CONFIG_FILE`, `..._ENGINE_CONFIG_FILE` (`internal/serviceconfig`; `monorepo-migration.md`) | A flat YAML file with the names of the environment variables; the environment wins. |
| Fleet enrollment | `robotelos fleet create <name> --class nonprod\|prod` prints the credential once; the control plane stores only its SHA-256 (`runtime/internal/controlplane/fleets/fleets.go`, `newToken`, `CreateFleet`) | Needs a platform administrator (`ROBOTELOS_PLATFORM_ADMINS`). |
| Fleet credential read from a file | `ROBOTELOS_FLEET_CREDENTIAL_FILE` | |
| Releases into a directory or into a data database | `ROBOTELOS_FLEET_RELEASE_DIR` or `ROBOTELOS_FLEET_DATA_DATABASE_URL_FILE` | A directory cannot serve a canary candidate (`deploy/helm/README.md`). |
| Separate schemas | `db/control/migrations`, `db/data/migrations` (applied alone), `db/migrations` | One PostgreSQL server with one database per plane and fleet is enough for development. |
| `robotelos dev up` | `runtime/internal/devstack` | PostgreSQL in Docker, migrations, the gateway in the CLI process; no control plane, no fleet agent, no UI, no identity provider. |
| A host-run control plane with Keycloak, MCP server and data plane | `scripts/ui-e2e.ps1` | A test script, read not run; it shows the processes start without Kubernetes. |

Not there: one binary that is control plane or fleet depending on a file. The owner's picture ("the same server binary, started again with a file that names the control plane and a join credential") maps onto three existing binaries: `robotelos-control-plane` once, and per fleet `robotelos-fleet-agent` (the join, outbound only) plus `robotelos-data-plane` (gateway, engine) on that fleet's database. Open question 2 asks whether that is enough.

Known limit that this slice does not remove: the gateway does not read releases yet, so a rollout is reported by the fleets and not served to a conversation (`deploy/helm/README.md`, "The split is reported, not served"). Not re-checked in the code for this plan.

### R7a. The CLI links no server code

**Goal.** The released `robotelos` binary contains no gateway, data plane, control plane or engine package, and `robotelos dev up` still gives the stack it gives today.

**Why.** Owner decision 9. Today the gateway runs inside the CLI process.

**Size** L. **Depends on** R1 (version comparison), R3 (the server archive exists). **Test-first:** R7.2, R7.4.

- [ ] R7.1 Design check with the owner: where the process supervision lives, how the devtools build (`-tags devtools`, which `internal/architecture/release_test.go` requires to link the sandbox and the control agents into `cmd/robotelos`) is kept, and open question 3 (`db migrate`, `db rotate-epoch`).
- [ ] R7.2 Architecture test, first and failing: the release build of `cmd/robotelos` links none of `runtime/internal/gateway`, `dataplane`, `engine`, `controlplane/...`, `devstack`.
- [ ] R7.3 `dev up` finds `robotelos-data-plane` (and `robotelos-migrate` if migrations leave the CLI) next to its own executable, then on `PATH`; a missing binary gives the download address of the matching server archive.
- [ ] R7.4 Version check: `dev up` runs `<binary> --version` and refuses a different major or minor version. Test with a fake binary.
- [ ] R7.5 Child processes: configuration through a generated file in the state directory, logs to files there, stop on Ctrl-C with the grace period the servers already have, no orphan after a crash of the CLI (test on Linux and Windows).
- [ ] R7.6 Remove the Depguard exemption of `dev.go` in `.golangci.yml`; amend ADR 0033; update `runtime/app/cli/README.md` and the `dev` usage text.

**Acceptance.** `go list -deps ./cmd/robotelos` names no server package (the test of R7.2). With the CLI and server archives of one version unpacked into one directory and Docker running, `robotelos dev up` serves the gateway on `127.0.0.1:8787` as today, and `robotelos dev status` shows it. With a server binary of another minor version it refuses and names both versions.

**Risks.** Process handling differs on Windows (no SIGTERM; job objects). The devtools build must keep its tests. `dev doctor` must report a missing server binary.

### R7b. Several fleets on one machine

**Goal.** `robotelos dev up --fleets 2` (name to be agreed) gives one control plane and two fleets that have joined it, on one machine, without Kubernetes, and a rollout applied through the CLI is reported `Ready` by the fleet it targets.

**Why.** Owner decision 10: simulate two clusters locally.

**Size** L. **Depends on** R7a. **Test-first:** the acceptance test of R7.13, written first against the supervisor with fake binaries.

Missing today, each a task after the design check:

- [ ] R7.7 Design check with the owner: the command shape (flags of `dev up`, or `dev fleet add <name>`), the state directory layout (`~/.robotelos/dev/control`, `~/.robotelos/dev/fleets/<name>/` with `config.yaml`, `credential`, `cache/`), ports per fleet, and the parity table below.
- [ ] R7.8 Identity provider: Keycloak from Docker with the development realm (as `deploy/dev/docker-compose.yaml`, profile `web`), or a smaller development issuer. The `accounts` role does not start without one.
- [ ] R7.9 Databases: one PostgreSQL container with the databases `robotelos_control` and `robotelos_data_<fleet>`, the logins and role memberships that the charts create with `bootstrap.sh` and `roles.yaml`, each chain applied to its database. Also accept an existing PostgreSQL address instead of Docker.
- [ ] R7.10 Start the control plane (`accounts,reconciler,fleets`; coordinator and Control API on loopback) from a generated configuration file, with a first platform administrator.
- [ ] R7.11 Per fleet: create it through the Control API (the existing `Fleets/CreateFleet`), write the credential to the fleet's file with owner-only permissions, grant the fleet to the development account, start `robotelos-fleet-agent` with `ROBOTELOS_FLEET_PROJECT_POOLS=false`, a loopback coordinator address and that fleet's data database, and start `robotelos-data-plane` for the fleet on its own ports.
- [ ] R7.12 `dev status`, `dev down` and `dev doctor` know the control plane and every fleet. `dev down` does not delete credentials unless asked.
- [ ] R7.13 Acceptance test (integration tag): two fleets join, `robotelos fleet list` shows both connected, a rollout to `dev` is reported by the nonprod fleet only. It reuses the checks of `runtime/internal/controlplane/e2e` where they fit.
- [ ] R7.14 Document the manual form of the same thing: start `robotelos-control-plane`, then `robotelos-fleet-agent` with a configuration file that names the control plane address and the credential file. This is the owner's "join" without the CLI.

Parity, to be filled in at the design check. `dev` commands act on the local machine and are CLI only, as today. Anything that becomes a Control API capability gets all three surfaces.

| Capability | CLI | MCP | UI | New in R7b |
|---|---|---|---|---|
| Start, stop, inspect the local stack | `robotelos dev up\|down\|status\|doctor` | none: local process control is not a Control API capability | none | flags only |
| Create a fleet, get its credential once | `robotelos fleet create` (exists) | check `MCP-CAPABILITY-INVENTORY.md` and the tool list at the design check; not verified here | check `ui/` at the design check; not verified here | no |
| List fleets and their connection | `robotelos fleet list` (exists) | as above | as above | no |
| Grant a fleet to an account | `robotelos fleet grant` (exists) | as above | as above | no |

If the design check finds a fleet capability that the MCP server or the UI lacks, that gap is its own task and is not hidden inside R7b.

**Acceptance.** On a machine with Docker and the two archives: `robotelos dev up --fleets 2` ends with a line per process; `robotelos fleet list` shows two fleets with an open session; stopping one fleet's agent shows that fleet disconnected and leaves the other untouched; `robotelos dev down` stops every process it started.

**Risks.** The local stack grows to about seven processes and two containers: startup order and readiness need the same care as the chart's init containers. The credential of a fleet is shown once: the supervisor must write it before anything can fail, or rotate it on the next start. Running without TLS is loopback only by the servers' own checks; a non-loopback address must stay refused.

## R8. Verification spikes

Each spike is a throwaway branch and at most half a day. The result is written into ADR 0037 ("Not verified" becomes a decision or a correction) in the change that uses it.

| Id | Question | Done in | How it is answered | If the answer is no | Result |
|---|---|---|---|---|---|
| R8.1 | Does `dockers_v2` build linux amd64 and arm64 images from prebuilt binaries without QEMU when the Dockerfile only copies? | first task of R3 | `goreleaser release --snapshot` on an amd64 runner without `setup-qemu-action`; `docker image inspect` of the arm64 image | arm64 on a native runner, or `docker buildx` called by the workflow | **Answered by the CI log (job 144107525976, 08:12:34Z):** Yes, without QEMU. `ls /proc/sys/fs/binfmt_misc` printed only `llvm-20-runtime.binfmt`, `llvm-21-runtime.binfmt`, `llvm-22-runtime.binfmt`, `python3.14`, `register`, `status`. `docker buildx inspect --bootstrap` printed Driver `docker-container` and Platforms `linux/amd64, linux/amd64/v2, linux/amd64/v3, linux/amd64/v4, linux/386` (no linux/arm64, no QEMU), yet the arm64 images were built and their architecture inspected: copy-only Dockerfiles need no emulation. The arm64 images were inspected, not run. **Earlier local result (2026-12-03, Docker Desktop):** Yes, with the Docker Desktop caveat. `goreleaser release --snapshot --clean` (v2.20.3 via `go install github.com/goreleaser/goreleaser/v2@v2.20.3`, Windows, Docker 29.8.2) built linux/amd64 and linux/arm64 images from prebuilt binaries with a Dockerfile of `ARG TARGETPLATFORM` and `COPY $TARGETPLATFORM/<bin>`; no `RUN`. Local names: `<image>:<tag>-amd64` and `<image>:<tag>-arm64` for every tag; `docker image inspect` shows `amd64` and `arm64`, entrypoint and user as set. Run with `docker buildx build --platform linux/<arch> ... --load`. Not verified locally: absence of QEMU (Docker Desktop has binfmt; the arm64 image ran only because of it). Not verified: a Linux amd64 runner without `setup-qemu-action`. |
| R8.2 | Which `docker_signs` and `signs` arguments give cosign keyless signatures? | R5, in `snapshot.yml` first, then confirmed on `v0.1.0-rc.1` | sign a snapshot image, `cosign verify` with the workflow identity | sign in a workflow step after GoReleaser, by digest | open |
| R8.3 | Which login step does GoReleaser need for GHCR? | R5.3, first run of `snapshot.yml` | `docker/login-action` with `GITHUB_TOKEN`; a push succeeds | a fine-grained token as a repository secret, with the owner's agreement | open |
| R8.4 | Can `extra_files` carry a directory (licenses, migrations)? | first task of R3 | a directory entry in a snapshot build; list the image content | one concatenated license file per binary; migrations embedded in `robotelos-migrate` (ADR decision 17) | **Result (2026-12-03):** Yes. A directory in `dockers_v2.extra_files` is copied into the build context under its own relative path (`licenses-src` gives `COPY licenses-src/ /licenses/`; `migsrc` holding `app`, `control`, `data` gave `/migrations/app, control, data` with all 87 `.sql` files, in both architectures). Archives take directories in `files` (not `extra_files`, which is a release/checksum field), also `src: "dir/**/*"` with `dst`. A `before` hook output directory must be outside `dist/`. Also: archives of mixed platform sets need `allow_different_binary_count: true`. |
| R8.5 | Does `dockers_v2` pass build arguments, so that one Dockerfile serves six images? | first task of R3 | one Dockerfile with `ARG APP`, two images | one Dockerfile per image | **Result (2026-12-03):** Yes. `dockers_v2[].build_args` (a map) gives `--build-arg APP=<name>`; one Dockerfile served two images. The `ENTRYPOINT` cannot use an `ARG`, so the Dockerfile copies to a fixed path (`/usr/local/bin/app`) or each image needs its own `ENTRYPOINT`; decide in R3.3 (the binary name in the image matters for charts that override `command`). (Superseded: tags come from four IMAGE_TAG_n slots, see R3.1; the replace form was only the spike result.) Field names that work in v2.20.3: `id`, `ids`, `dockerfile`, `images`, `tags`, `labels` (map), `annotations` (map), `extra_files`, `platforms`, `build_args` (map), `flags`, `disable`, `sbom`, `hooks`, `retry`. Labels appear in `docker image inspect`; annotations are accepted but not visible on the local image (they apply to manifests). Other findings: `before` hooks run after `--clean` wipes `dist/` (a stale file was gone) and a hook that writes into `dist/` makes the run fail (`dist is not empty`), so write outside it; output survived. `snapshot.version_template: "{{ .Env.VERSION }}"` makes `{{ .Version }}` and the linker value equal the R2 value (`0.0.0-dev.14+fe2b3ee`, `--version` printed it); the variable must be set. `+` is invalid in an image tag (`invalid reference format`): use `{{ replace .Version "+" "-" }}`. Tag templates that render empty are dropped, and `{{ .Env.X }}` entries work for a fixed number of tags from R2. `slice .FullCommit 0 7` gives the fixed 7 characters; `.ShortCommit` is `none` without a git remote in a snapshot. `goreleaser check` fails without a remote (not a problem in the repository). Command: `goreleaser release --snapshot --clean` with `VERSION`, `HOOKOUT`, `EMPTYTAG` set; config and Dockerfiles in the report of task W1. |
| R8.6 | Does provenance attestation need `attestations: write`? | R5.6 | run the attestation step in `snapshot.yml` | add the permission and record it in the ADR | open |
| R8.7 | Does deleting old package versions break tagged multi-architecture images? | before R5.8 | dry run on the snapshot packages; compare the list with the manifests of `main` | a retention tool that follows manifest lists, chosen after a license check | open |

## Risks

| Risk | Effect | Handling |
|---|---|---|
| The first public tag exposes a mistake that cannot be withdrawn (a published version, a public image) | A bad `v0.1.0` stays visible | Release candidate first; draft release and `latest` only after the smoke test (ADR decision 19) |
| Two image build paths (local compile-in-image, release copy-only) | Local and released images differ | R4.5 and R4.8 move local scripts to the release path and delete the old Dockerfiles |
| Snapshot and release workflows drift | A release fails in a step the snapshots never ran | Shared reusable workflow (R5); the nightly smoke test |
| Chart restructuring breaks the kind installation, which CI does not run | Found late | R4 runs it by hand; R6 puts it into the nightly |
| Workflow with `packages: write` and OIDC runs third-party actions | Supply chain | Pin actions by commit; permissions per job; no long-lived secret |
| `make check` needs Docker and is slow or flaky on Windows (`monorepo-handover.md`) | A slice cannot show a clean gate locally | Use the CI result as `AGENTS.md` allows, and say so |
| R7a changes how the devtools build is assembled | Tests that require the devtools CLI to link the sandbox fail | Design check R7.1 before code |
| The version rule has a case nobody listed | A wrong tag on a public image | One implementation with table tests (R2.1); the release workflow refuses a tag it cannot parse |

## Open questions for the owner

1. **Does the CLI split (R7a) have to land before `v0.1.0`?** Recommendation: before `v0.1.0`, not before `v0.1.0-rc.1`. Otherwise the first public CLI links the gateway, against owner decision 9.
2. **Is "the same server binary" for control plane and fleets meant literally?** On `main` they are three binaries (ADR 0011, ADR 0033). Recommendation: keep them; the CLI starts the right ones and the server archive ships them together.
3. **Do `robotelos db migrate` and `robotelos db rotate-epoch` stay in the CLI?** They link the PostgreSQL driver and the embedded migrations, not a server. Recommendation: keep them for `v0.1.0`.
4. **Are the harness image and the voice gateway part of `v0.1.0`?** Recommendation: no (ADR decision 15).
5. **Is a snapshot on every push to `main` wanted in addition to the nightly?** Recommendation: both; drop the per-push run if the CI minutes are a problem.
6. **May the Windows and macOS server binaries be published as archives?** R7 needs them; they are built today but only the Linux ones are tested in CI. Recommendation: publish them, labelled "for local development".

## Resuming this work

- Work happens on the branch `feat/release-and-binaries`, cut from `main` at `418aca1`, in a worktree of its own (`robotelos-release` next to the main checkout at the time of writing). This document and ADR 0037 are its first content.
- An earlier, uncommitted draft exists outside this repository, in the owner's checkout of the predecessor repository (the one from before the rename, branch `feat/goal-manager`). R1 is built here and does not depend on it; it is kept as a reference only:
  - `internal/version/version.go`, `version_test.go`, `stamp_test.go`: a first implementation of R1.1 and R1.2, now superseded by `internal/version` in this repository.
  - `docs/architecture/design-release-and-publishing.md`: the first design. Its ideas are in ADR 0037. Its parts about splitting CLI and server into binaries, about one combined chart and about image names are out of date: `main` already has six binaries and two charts.
  - The absolute path is not written here: a tracked file must not contain the retired product name (`internal/architecture/legacy_name_test.go`). The owner knows the location.
- Nothing of that draft is in this repository. If the old checkout is gone, R1.1 is written from ADR decision 12 alone; nothing else depends on it.
- To continue: read ADR 0037, then the Status table above, then the first slice that is not done. Ask the owner the open questions that block that slice before starting it.
