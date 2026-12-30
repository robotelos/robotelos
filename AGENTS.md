# AGENTS.md

Instructions for coding agents working in this repository. Human-facing setup and contribution notes are in `README.md`.

## Before editing

- Run `git status`. Preserve changes you did not make. Do not assume the branch or remote state.
- Read `docs/README.md` (the index of all documents with their status) and `docs/architecture/README.md` (glossary and status convention). Implement from documents with status `IMPLEMENTED` or `TARGET` and from Accepted ADRs, not from older material.
- Current work: `docs/architecture/README.md`, section "Current work"; for the agent platform (strategies `goal_task` and `react`) start at `docs/architecture/robotelos-agent/README.md`. Execution model: `docs/adr/0002-engine-owned-progression-and-operation-ledger.md`. Product invariants: `docs/PRD.md`.
- Requirements and the reasons behind decisions are also kept in the specification under `architecture/arc`, published at https://robotelos.dev/architecture/. Its pages are drafts, not accepted requirements. When one of its pages differs from an Accepted ADR or from the code, the ADR or the code wins; correct the page in the same pull request, or raise the difference as an issue. Check changes with `go run ./cmd/robotelos-arc lint`. A new ADR starts with the section `## In short` (problem, options and decision in plain words) and needs its entry there: `go run ./cmd/robotelos-arc spec decision docs/adr/<file> --write`. `robotelos-arc lint` checks both.
- `features/durable-substrate-slice.md` describes an earlier scaffold. Verify its claims against the code and do not extend it ahead of the protocol slice.
- Keep each change to the smallest demonstrable vertical slice. Do not add planner, Goal Manager, Behavior Tree or multi-agent features unless the task asks for them.

## Toolchain

- `mise.toml` pins the development tools (Go, golangci-lint, govulncheck, Buf and the protobuf plugins, Node, pnpm, Hugo, kind, kubectl, Helm) and `mise.lock` locks them. Use these tools. Do not install other versions globally, and do not `go install`, `npm install -g` or download a tool that `mise.toml` already provides.
- Run commands non-interactively with `mise exec -- <command>`, for example `mise exec -- make test` or `mise exec -- go test ./...`. A shell where `mise activate` already ran, or with mise's shims on `PATH`, needs no prefix. `mise run <task>` runs a task of `mise.toml` (`test`, `lint`, `generate`, `check`).
- First use in a clone: `mise trust` and `mise install`. Neither changes tracked files or starts services.
- `GOTOOLCHAIN=local` is set by mise, so Go never downloads another toolchain. If `go.mod` needs a newer one, raise `go` in `mise.toml` together with `go.mod`.
- To add or change a tool: edit `mise.toml`, run `mise lock` and `mise install`, and commit `mise.toml` and `mise.lock` together. Never write `mise.lock` by hand. Keep the versions in step with the sources listed at the top of `mise.toml`.
- Where mise cannot be installed or cannot reach its download hosts, say so, install the pinned versions by other means if you can, and do not claim a check ran with tools you could not install. CI is the gate.
- mise provisions tools; it is not a sandbox. It does not change the permissions or isolation of the agent session.
- The container engine (Docker or Podman, for Testcontainers, Compose and kind) and GNU Make come from the host.

## Commands

Run from the repository root.

- Full gate: `make check` (runs `fmt-check`, `generate-check`, `build`, `coverage`, `vet`, `lint`). CI runs the same tests and floors on every pull request and on pushes to `main` (in parallel shards: `make coverage-tests` per shard, then `make coverage-gate`), so the local run is required only for changes to shared code, generated code, the Makefile or the gate itself. For any other change, run `go vet` and the tests of the packages you touched, report those commands and their results, and cite the CI result for the full gate.
- A local `make check` that fails in packages the change does not touch, while those packages pass when run alone, is machine load, not a result of the change. Say so in the report and do not claim the full gate passed.
- Shared git hooks (`.githooks/`: gofmt, SPDX headers and a secret scan before a commit; build, vet and lint before a push): `make hooks` once per clone. They do not replace `make check`.
- Windows without make: `./scripts/check.ps1` (fmt, build, binaries into `dist/`, test, vet, lint)
- Build version: `make version` prints `VERSION`, `COMMIT`, `TREE_STATE`, `DATE`, `IMAGE_TAGS`, `CHART_VERSION` from the git tags (`scripts/buildversion`, ADR 0037); `make binary-<name>` stamps it and needs the full history (`fetch-depth: 0` in CI). A build without Make (`go build`, `go install`) reports only the fallback of `debug.ReadBuildInfo`.
- Platform tests: `go test ./...`
- Console Go tests: `go test ./apps/console/...`
- Benchmarks of the delivery path: `make bench-save NAME=before`, then after the change `make bench-save NAME=after` and `make bench-compare OLD=before NEW=after`. Windows: `scripts/bench.ps1`. A change that claims a speed-up cites the `benchstat` result. See `docs/architecture/benchmarks.md`.
- Coverage gaps: `make coverage-gaps`
- Regenerate generated code: `make generate`
- PostgreSQL integration tests: `make test-integration` (needs a running container engine or `ROBOTELOS_TEST_DATABASE_URL`)
- Substrate integration tests need a live cluster. Setup is in `features/local-development.md`.

## Architecture

- Greenfield Go. Do not add TypeScript API, schema or storage compatibility unless a requirement asks for it.
- Main placement: deployable mains live only in `cmd/<name>/` (thin composition root; logic in an app package). Tooling mains are declared with a reason in `internal/architecture/mains.yaml`; `internal/architecture/mains_placement_test.go` enforces it. Add no new `package main` outside `cmd/` without a `mains.yaml` entry. A main in `cmd/` cannot import a component's `internal/`, so put its logic in a public package such as `runtime/app/<name>`.
- One Go module at the root. Dependency direction is enforced by Go `internal/` visibility, Depguard in `.golangci.yml`, and `internal/architecture` tests. Desktop GUI and native voice builds have dedicated build tags.
- The Harness contract is `api/proto/robotelos/harness/v1/harness.proto` (a prototype with `Start` and `Inspect`; the stream of ADR 0002 is not built; "Harness" means the `harness/` runner, see the glossary in `docs/architecture/README.md`). Never hand-edit generated code under `api/robotelos/harness/v1/`.
- Robotelos owns Goals, Tasks, AgentExecutions, attempts and fencing, authorization, interaction state, effects, durable progress and customer-visible results.
- Agent Substrate owns actor hosting, placement and host lifecycle. A Substrate actor is never a Robotelos execution or effect identity.
- Keep Substrate protobufs and Kubernetes types inside adapters. Keep domain and application packages free of provider-specific models.
- Persist dispatch intent before any external execution. Keep dispatch and effect identities stable. Represent ambiguous external outcomes as `UNKNOWN`. Never claim exactly-once effects without evidence.
- Treat transport, provider and host lifecycle as replaceable. Add an interface only where a real test or replacement seam exists.
- Treat Substrate behavior as an assumption until it is verified on a live cluster or in an authoritative source.
- Use AX and Substrate as design references, not as Robotelos's domain model.

## Go

- Use the toolchain pinned in the root `go.mod`.
- Prefer the standard library, small packages with clear ownership, consumer-defined interfaces and explicit constructors.
- Pass `context.Context` through I/O and lifecycle calls. Close connections and other resources deterministically.
- Wrap errors with operation context and `%w`. Avoid process termination outside `cmd/` entry points.
- Validate configuration explicitly at startup. Never commit credentials, tokens, private keys or local secret files.
- Add or update focused tests with every behavior change. Cover idempotency, retries, fencing, cancellation, failure mapping and resource cleanup at the boundary they affect.
- Add an SPDX header to new Go and proto files: `pwsh scripts/license-headers.ps1 -Fix`.

## Design

- One responsibility per package, type and function. A component that mixes duties (for example claim, send and record in one function, or a `run` that parses configuration, wires, serves and shuts down) is split so that each part is testable alone. Flag a component that is too large when you touch it; propose its split as its own change, not inside a behavior-neutral move.
- Users of an interface do not know its implementation. The consumer defines the small interface; only a `cmd/` entry point (the composition root) imports implementations and wires them. Go enforces `internal/` by path only, so the architecture tests and Depguard carry the rest.
- Use the patterns that fit Go, and name the one you use (or say that none fits): consumer-defined interfaces, function types as strategies, adapters at provider boundaries, decorators as wrapping types or middleware, functional options, small orchestrators for fixed sequences, composition instead of inheritance. A pattern serves a real test or replacement seam, not ceremony (see "Architecture").
- Every goroutine has an owner, a context that ends it and a known place where it is waited for. Choose channels or a mutex deliberately, bound worker pools (`errgroup`), hold no lock across I/O, and run independent work in parallel where it lowers latency. Cover cancellation and goroutine leaks in tests.

## Coverage

- `make check` enforces per-package and total floors in `.testcoverage.yml`. The gate counts the unit tests and the integration tests (`-tags=integration`), so `make check` needs a running container engine or `ROBOTELOS_TEST_DATABASE_URL`, like `make test-integration`.
- When the gate fails, add tests that assert behavior. A test that only executes code does not count.
- Never lower a floor. Raise one only after tests exist, to the new coverage rounded down.
- Do not add exclusions to make a package pass. A package that needs PostgreSQL is not a reason for one: its integration tests count.

## Nested instructions

- `db/AGENTS.md`: migrations, row-level security, pgTAP tests.
- `harness/AGENTS.md`: harness design rules and conformance checks.
- The nearest `AGENTS.md` to the file you edit applies in addition to this one.

## Licensing

- The project targets Apache-2.0. Preserve that. Flag missing or conflicting license metadata instead of changing it silently.
- Dependencies must use a permissive license. The allowed list is in `scripts/dependency-licenses.ps1`. Adding a license to that list needs a recorded decision with a reason.
- Check the upstream license before copying source or assets.

## Diagrams

- Draw or change a diagram for `README.md` or the Hugo website (`site/`) with the [diagram-design](https://github.com/cathrynlavery/diagram-design) agent skill (MIT; `npx skills add cathrynlavery/diagram-design`). If the skill is not installed, ask the user to install it instead of hand-drawing a substitute. It runs third-party code.
- Onboard the skill with the project palette, not its defaults: `design/robotelos/diagram_kit.py` for the README, `site/assets/scss/_design_tokens.scss` for the website.
- Follow the skill's rules: one diagram type, one or two focal nodes, no shadows, and delete a node or line before adding one. A diagram with more than nine nodes is probably two diagrams.
- README diagrams are standalone SVG files in `design/robotelos/`. `design/robotelos/build-readme-diagrams.py` generates them with a helper (`diagram_kit.py`) that follows the skill's rules (orthogonal connectors with r=8 bends, label masks, at most two focal elements, at most nine nodes). A diagram the script does not cover is exported from the skill with `/export-diagram --svg-only`. Design at the README width of about 800px so the text stays readable at 780px. Check that the SVG parses, render it and look at it, and add the SPDX header.
- Keep the source of every generated diagram next to it (the skill's HTML or a build script) and edit that, never the SVG. Website diagrams stay partials in `site/layouts/_partials/diagrams/` generated by `site/scripts/`.
- Content must follow the canonical documents and the maturity notes in `site/data/maturity.yaml`. Do not draw a design as if it were built.

## Commits

- Sign off every commit: `git commit -s`. The `Signed-off-by` line must match the commit author (Developer Certificate of Origin, see `CONTRIBUTING.md`). A pull request with an unsigned commit is not merged.
- After an amend or a rebase, re-sign the commits: `git commit --amend -s` for the last one, `git rebase --signoff origin/main` for the branch.

## Secrets

- Never put a real token in a command transcript or a source file.

## Windows

- If `go` is not on `PATH` in the current shell, invoke it by its full path.
- If the default Go build cache is inaccessible, set `GOCACHE` to a writable temporary directory for that shell.
- Integration tests start PostgreSQL with Testcontainers. The Makefile sets `DOCKER_HOST` to the Docker Desktop pipe on Windows; run `go test -tags=integration` directly with the same value, or packages fail at start with "rootless Docker is not supported on Windows".

## Keeping this file current

- Update the relevant long-lived architecture specification or agent instruction when architecture, verified behavior, commands or known gaps change. Issue-specific plans and progress belong in the canonical versioned GitHub issue comment; do not add or update a tracked operational plan by default.
- Do not run destructive cluster or repository cleanup unless the task explicitly requires it.

## Development workflow

Every development task follows three stages: plan, implement, and review.

- **Plan:** Before editing, inspect the working tree and applicable instructions and canonical documents. For a GitHub issue, use the versioned managed issue comment as the authoritative source for milestones, tasks, dependencies, acceptance status, evidence references, blockers and code checkpoints; read and change it only with the `robotelos-arc` CLI (`plan show/next/validate/init`, `plan task start|done|block|add`, `plan publish`); without the binary on `PATH`, run `go run ./cmd/robotelos-arc`. The skills are checked in, so there is nothing to install here; after a change to `internal/agentinit/bundle`, run `robotelos-arc skills update` and commit the result. `plan next` is read-only and available to issue readers; writes still require the managed comment's authorized owner. Persist online transitions through the authenticated CLI and verify read-back. If an explicit offline mode is needed, keep its operation cache untracked and reconcile it deliberately. For work without a GitHub issue, keep a short-lived plan in task notes. Do not create a repository plan file by default.
- **Implement:** Deliver the smallest useful vertical slice. Follow the repository and nearest-directory instructions for focused tests and validation. For multi-step work, verify each milestone before continuing and update the canonical issue comment when progress or decisions change. Keep only long-lived specifications, ADRs, templates, skills, source code and tests in Git.
- **Review:** After implementation, run a separate review pass against the complete diff and the task’s acceptance criteria. For code changes, delegate this pass to the project-scoped `reviewer` agent when available. The reviewer must inspect without editing and return only actionable findings, with severity, file/line evidence, impact, and a suggested correction. The implementation agent evaluates each finding, fixes valid issues, reruns affected checks, and requests another review if fixes materially change behavior. For documentation-only or mechanical changes, the implementation agent may perform the review directly.
- **Pull request:** Every code change has a GitHub issue. Name the branch `<type>/<issue>-<slug>`. The pull request says `Closes` or `Refs` the issue as `robotelos/robotelos#<n>`, and its title is `type(scope): subject (#<n>)`: `type` is `feat`, `fix`, `refactor`, `perf`, `test`, `docs`, `ci` or `chore` and matches the branch prefix; `scope` is optional and one of `cli`, `control-plane`, `data-plane`, `mcp`, `ui`, `e2e`; a `docs` pull request may omit `(#<n>)` or carry the `no-issue` label, which exempts nothing else. Dependabot pull requests (author `dependabot[bot]`, branch `dependabot/...`) are exempt. The `pr-issue-link` check enforces this. Details are in the `github-pr-workflow` skill.
- **Close out:** Report the plan outcome, files changed, review findings and their disposition, and the exact validation commands and results. Do not claim a check passed unless it was run.

Keep process proportional: small tasks need a short plan and review, not a new plan document. Use the issue comment for written milestones and repeated review cycles for larger or higher-risk work.

## Code review rules

- Check behavior, authorization and tenant isolation, durable state transitions, retries and idempotency, fencing, cancellation, ambiguous external outcomes, resource cleanup, API compatibility, and missing behavioral tests where relevant to the diff.
- Check the rules under "Design": single responsibility, implementations hidden behind consumer-defined interfaces, a justified pattern, and goroutine ownership and cancellation. Report a component that has grown too large as a finding only when the diff makes it larger.
- Verify changes against the canonical documents and invariants listed above. Treat Substrate behavior as unverified unless the change includes evidence from an authoritative source or a live-cluster check.
- Lead with concrete findings. Include file and line references, explain user-visible or operational impact, and distinguish confirmed defects from questions or assumptions.
- Do not report style preferences, speculative risks without a plausible failure path, or issues unrelated to the diff. State explicitly when no actionable findings remain.
- The review pass is read-only. The implementation agent owns remediation and verification.

<!-- robotelos-managed:issue-workflow begin -->
<!-- Generated by robotelos-arc init; edit the canonical skill instead. -->
For issue work, follow the `.agents/skills/robotelos-issue-workflow/SKILL.md` skill. The live GitHub issue plan is authoritative; never commit a per-issue plan file.
<!-- robotelos-managed:issue-workflow end -->
