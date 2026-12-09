# Contributing

Thank you for helping with Robotelos. This guide covers the basics. The full guidance for coding agents and contributors is in [AGENTS.md](AGENTS.md), and the documentation is in [site/](site/).

## Before you start

1. Read [docs/README.md](docs/README.md) to find the canonical documents. Implement from those.
2. Check `git status` and keep unrelated changes out of your commit.
3. Keep changes small. The project grows one vertical slice at a time.

## Development tools

The toolchain is pinned in [mise.toml](mise.toml) and locked in [mise.lock](mise.lock). Install [mise](https://mise.jdx.dev/installing-mise.html), then run `mise trust` and `mise install` once in the clone. That gives you the Go, golangci-lint, Buf, protobuf plugin, Node, pnpm, Hugo, kind, kubectl and Helm versions CI uses; do not install them globally in other versions. GNU Make and Docker (or Podman) come from your system. See [local development](features/local-development.md#toolchain-with-mise) for shell activation, Windows, IDEs and upgrades.

To change a tool version, edit `mise.toml`, run `mise lock` (it refreshes every platform already in `mise.lock`), then `mise install`, and commit both files together. Never edit `mise.lock` by hand.

## Making a change

```bash
make check    # gofmt -s check, regenerates protobuf, builds, tests, vets and lints the platform module
```

Without an activated shell, run it as `mise exec -- make check`. On Windows without `make`, run `./scripts/check.ps1` in PowerShell (or `mise run check`).

`make fmt-check` (or `./scripts/check.ps1 fmt`) runs the `gofmt -s` check on the tracked Go files. The lint step uses the golangci-lint from `mise install`.

### Git hooks (recommended)

The repository carries shared hooks in `.githooks/`. Git never installs hooks on clone, so turn them on once per clone:

```bash
make hooks            # or: sh scripts/install-hooks.sh
```

- **pre-commit** (seconds): `gofmt` on the staged Go files, the SPDX header on the staged Go and proto files, and a secret scan of the staged changes (needs [gitleaks](https://github.com/gitleaks/gitleaks); skipped with a warning if it is not installed).
- **pre-push** (about 30 seconds with a warm cache, several minutes the first time): `go build`, `go vet` and `golangci-lint` on the root module.
- The full gate (`make check`: protobuf generation, coverage floors, the PostgreSQL integration tests, the voice chain) runs in CI, not in a hook.
- Hooks help but do not enforce: `--no-verify` skips them. CI is the gate.

- Add or update focused tests with every behavior change.
- A test in internal/architecture rejects the retired product name in file names and contents; if it fails, rename the file or reword the text.
- Database changes go in a new migration file. Never edit an applied migration.
- Go and protobuf files start with an SPDX header:

  ```go
  // SPDX-FileCopyrightText: 2026 Robotelos contributors
  // SPDX-License-Identifier: Apache-2.0
  ```

- If you change architecture, behavior, commands or known gaps, update the matching page in `docs/` or `site/`.

## Pull requests

- Describe what changed and why, and link the issue or design document it implements.
- Keep one topic per pull request.
- Make sure `make check` passes.
- Tests that need PostgreSQL or a Substrate cluster are opt-in; see [Local development](features/local-development.md) for how to run them.

## Licensing

Robotelos is licensed under Apache-2.0. Submit only work you created or are legally authorized to contribute. Every non-merge commit in a pull request must include a Developer Certificate of Origin (DCO) sign-off from its author. Create commits with `git commit -s`; the `Signed-off-by` email must match the commit author's email. CI checks every pull-request commit. By submitting a contribution, you represent that you have the right to submit it and agree that it is licensed under Apache-2.0. Do not copy code from other projects unless its license allows it, and say where it came from.

### Developer Certificate of Origin (DCO)

Every commit must be signed off. A sign-off certifies that you wrote the change or otherwise have the right to submit it under the project's license, as stated in the [Developer Certificate of Origin 1.1](https://developercertificate.org/). Add it with `git commit -s`, which appends a line with the name and email of your git configuration:

```text
Signed-off-by: Jane Doe <jane@example.com>
```

Use your real name. If you forgot the sign-off, add it to every commit of the branch with `git rebase --signoff origin/main` and push again. Pull requests whose commits lack a sign-off are not merged.

## Conduct

Everyone in project spaces follows the [Code of Conduct](CODE_OF_CONDUCT.md).

## Who to ask

Open an issue for questions and proposals. For decisions about direction, see [MAINTAINERS.md](MAINTAINERS.md).
