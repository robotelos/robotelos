# ADR 0008: License strategy

- **Status:** Accepted, 2026-11-23. Apache-2.0 for the whole repository. The contribution and trademark questions below are open.
- **Implemented:** yes (2026-11-25). `LICENSE` is Apache-2.0; `REUSE.toml` and `.github/workflows/license.yml` exist. The contribution and trademark questions are open.
- **Date:** 2026-11-23
- **Scope:** Under which license the repository's own code is published, what contributors grant, and what the build and CI must enforce. Not the licenses of dependencies (checked by `scripts/dependency-licenses.ps1` and `ui/scripts/check-licenses.mjs`) and not the web architecture (ADR 0007, ADR 0012).
- **Evidence:** the repository (`LICENSE`, `REUSE.toml`, `CONTRIBUTING.md`, `AGENTS.md`, `internal/architecture`) and the dependency inventory from go-licenses (all permissive). That the CNCF accepts projects under Apache-2.0 is **from memory**; read the CNCF project and licensing policy before applying.

## In short

**Problem.** The project had to choose between an OSI open-source licence and source-available licences, and wanted to keep the path to the Cloud Native Computing Foundation open.

**Options.**

- Source-available (FSL, BSL)
- AGPL
- Apache-2.0 for the whole repository

**Decision.** Everything in the repository is Apache-2.0, with no second licence for any directory. Every file carries an SPDX header or is covered by `REUSE.toml`, and a CI check enforces it.

## Context

An earlier version of this ADR compared Apache-2.0 with source-available licenses (FSL, BSL) and AGPL. The project chose to stay open source in the OSI sense and to keep the path to the Cloud Native Computing Foundation open, which rules out a field-of-use restriction.

## Decision

1. **The whole repository is licensed under Apache-2.0**: the protocol, the SDKs, the harness contract, the runtime, the deployment material and the Console. There is no second license for any directory.
2. **Every file carries or is covered by that license.** Go and proto files carry an SPDX header; `REUSE.toml` covers the rest. The `source headers` and `reuse lint` checks enforce this.
3. **Nothing under another license is shipped in the repository.** Third-party code is allowed only under a permissive license, with its notice kept. A `NOTICE` or `THIRD_PARTY_NOTICES` file is added when the first such code is copied in. Code under a commercial or source-available license is not copied in. The user interface was once derived from a commercial starter kit; its files were rewritten independently and checked against the kit's baseline, see `docs/architecture/ui-independence.md`.
4. **Dependencies must be permissive.** The allowed list is in `scripts/dependency-licenses.ps1`; adding a license to it needs a recorded decision with a reason. The production npm packages of `ui/` and `sdk/control-api-ts/` are checked against the same list by `ui/scripts/check-licenses.mjs`.
   - **Exception, approved by the owner on 2026-12-30:** the npm package `caniuse-lite`, and only that package, may be under exactly CC-BY-4.0. Reason: it is a data package (browser support tables), and `next` itself declares it as a dependency, so the web UI cannot be installed without it. CC-BY-4.0 asks for attribution: the UI image ships the package's own licence file under `/licenses/npm/caniuse-lite@<version>/`, copied by `ui/scripts/collect-licenses.mjs`. CC-BY-4.0 is not added to the allowed list; every other package under it fails the check.

## Consequences

- Anyone, including a cloud provider, may run Robotelos as a paid service or embed it in a product, with no obligation to the project. This is accepted. A hosted offering competes on operation, support and integration, not on a license.
- The project can apply to the CNCF. Joining normally changes who owns the name and how contributions are signed off (see the open decisions).
- ADR 0007's statement that Robotelos is open source under Apache-2.0 holds.

## Open decisions

1. **How contributors sign off:** the Developer Certificate of Origin (a `Signed-off-by` line, with an automated check) or a contributor license agreement. CNCF projects commonly use the DCO; confirm against the CNCF policy. Decide before the first external contribution is accepted, and add the choice to `CONTRIBUTING.md`.
2. **Trademark and name:** who holds the name and logo, and the short usage policy. The license does not cover marks. Joining a foundation usually moves the marks to it.
3. **Contributions made so far:** all commits are by the project owner and tools they used, so no outside grant is missing. Record this before the first release.
4. **Review of the license choice and of any notice obligations** by a lawyer, before publishing.
