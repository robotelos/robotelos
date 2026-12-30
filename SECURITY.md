# Security policy

## Supported versions

Robotelos is an early prototype. Only the `main` branch is supported. There are no released versions and no backports.

## Report a vulnerability

Report a vulnerability privately through GitHub private vulnerability reporting:
<https://github.com/robotelos/robotelos/security/advisories/new>

Do not open a public issue, discussion or pull request for a vulnerability, and do not post details anywhere public before a fix is available.

Please include:

- What is affected: the component, file or endpoint, and the commit you tested.
- The impact: what an attacker can do, and which tenant, account or data it reaches.
- Steps to reproduce, or a small proof of concept.
- Your environment (operating system, Go version, deployment).
- A suggested fix, if you have one.

Never include real credentials, tokens or customer data. Use test values.

## What to expect

| Step | Time frame |
|---|---|
| Acknowledge the report | within 30 days |
| Assess it (accepted or declined, with a severity) | within 60 days of the report |
| Fix and publish the advisory | within 120 days of the report |

If a report is accepted, we work on a fix with you through the private advisory and agree on disclosure before publishing it. If a fix needs longer than 120 days, we tell you why and agree on a new date. Once a fix is available, the advisory is published at <https://github.com/robotelos/robotelos/security/advisories>, with credit to the reporter unless they ask otherwise.

Reports about the handling of credentials, tenant isolation, authorization and fencing are in scope. Reports about a dependency are welcome; the fix is usually an update of that dependency.

## Dependency findings (SCA)

Known vulnerabilities and licences of dependencies are checked automatically:

- `govulncheck` runs on every pull request (job `govulncheck` of `.github/workflows/ci.yml`). A vulnerability that the code reaches fails the required check `ready to merge` and blocks the merge.
- The licences of the Go dependencies are checked against the allow list in `scripts/dependency-licenses.ps1` (job `dependency licenses` of `.github/workflows/license.yml`). Adding a licence to the list needs a recorded decision with a reason.
- The licences of the production npm packages of `ui/` and `sdk/control-api-ts/` are checked against the same list by `ui/scripts/check-licenses.mjs` (job `web-e2e` of `.github/workflows/ci.yml`, which is part of the required check `ready to merge`; job `npm dependency licenses` of `.github/workflows/license.yml`; and the build of the UI image). The only exception is `caniuse-lite` under CC-BY-4.0 ([ADR 0008](docs/adr/0008-license-strategy.md), decision 4).
- Dependabot alerts report known vulnerabilities in every ecosystem listed in `.github/dependabot.yml`.
- Dependency Review and OSV-Scanner run on every pull request, and OSV-Scanner also scans the whole dependency set on pushes to `main` and weekly. Both are part of the required check `ready to merge`. The DCO GitHub App checks the sign-off of every commit.

Remediation thresholds, counted from the day the finding is known:

| Finding | Threshold |
|---|---|
| A known malicious package | Remove at once; no release until it is gone |
| A reachable vulnerability (govulncheck) | Blocks the merge; fix before merging |
| Critical or high severity (Dependabot) | Fix within 60 days |
| Medium severity | Fix within 120 days |
| Low severity | Fix with the next routine dependency update |
| A licence not on the allow list | Blocks the release; replace the dependency or record a decision |

A finding that does not affect Robotelos (the vulnerable code is not reached, or the affected feature is not used) may be suppressed only by recording it as `not_affected` with a justification in [`robotelos.openvex.json`](robotelos.openvex.json), or by dismissing the alert with the same justification. Every suppression is reviewed like any other change.

Before any release, all SCA findings above the thresholds must be fixed or suppressed as described. The release gate enforces this: it requires a successful `ci.yml` and `license.yml` run on the exact commit being released (see [MAINTAINERS.md](MAINTAINERS.md), "Requirements of the gate").

## Static analysis findings (SAST)

CodeQL analyses every pull request and every push to `main` (GitHub code scanning, default setup). The repository ruleset on the default branch blocks a merge while the change has a CodeQL alert of security severity high or critical, or an alert of severity error. `golangci-lint` runs as part of the required check `ready to merge`.

| Finding | Threshold |
|---|---|
| Security severity critical or high, or severity error | Blocks the merge; fix before merging |
| Security severity medium | Fix within 120 days |
| Security severity low, warnings and notes | Fix when the code is next changed |

A finding may be suppressed only when it is not exploitable: dismiss the alert in code scanning as "false positive" or "won't fix" with a written reason. A suppression is reviewed like any other change.

## Vulnerability Exploitability eXchange (VEX)

[`robotelos.openvex.json`](robotelos.openvex.json) is an [OpenVEX](https://github.com/openvex/spec) document. It lists vulnerabilities in dependencies that scanners report but that do not affect Robotelos, each with a status `not_affected` and a justification. Add a statement in the same pull request that suppresses such a finding, and raise the document's `version` and `timestamp`. An empty list means no such finding is known.

## Project secrets and credentials

This covers the secrets the project itself uses, not the secrets of a Robotelos deployment (those are in [ADR 0005](docs/adr/0005-aws-secrets-and-credential-encryption.md) and [ADR 0016](docs/adr/0016-openbao-as-portable-secrets-backend.md)).

- **Storing.** A secret is never committed, in any form (see [AGENTS.md](AGENTS.md)). CI secrets are stored only as encrypted GitHub Actions secrets of the repository; today there is one, `CODECOV_TOKEN`. Prefer short-lived credentials to stored ones: releases and snapshots are signed keylessly with the workflow's OIDC identity and push with the workflow's own `GITHUB_TOKEN`, so no signing key or registry password exists. Local development credentials live in environment variables or in files outside the repository.
- **Accessing.** Only repository administrators can create or change Actions secrets; nobody can read a stored value back. Secrets are not passed to workflows of pull requests from forks. Jobs that can write releases, packages or tags run only from `main` and only after a required reviewer approves the protected environment `release`. Every workflow starts with read-only permissions and a job asks only for the scopes it needs.
- **Rotating.** Rotate a secret at once when it may have leaked or when someone with access to it leaves the project, and at least once a year otherwise. A secret that was committed counts as leaked: rotate it first, then remove it from the history with the owner's agreement; deleting the file alone is not enough.
- **Detecting.** The shared pre-commit hook scans staged changes with gitleaks (`make hooks` turns it on). GitHub secret scanning and push protection are to stay enabled for the repository.

