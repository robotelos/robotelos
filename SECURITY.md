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

Maintainers aim to acknowledge a report within 7 calendar days and provide an initial assessment within 14 calendar days. If we need more time, we will say so through the private advisory. If a report is accepted, we work on a fix with you and agree on disclosure timing before publishing details.

Reports about the handling of credentials, tenant isolation, authorization and fencing are in scope. Reports about a dependency are welcome; the fix is usually an update of that dependency.


## Public vulnerability information

For confirmed vulnerabilities, maintainers publish a GitHub Security Advisory after a fix or mitigation is available and coordinated disclosure timing has been agreed. The advisory should identify affected and fixed versions or commits, severity, impact, and any workaround. If a report is not confirmed, no vulnerability advisory is published. Public advisories are available from the [repository security advisories](https://github.com/robotelos/robotelos/security/advisories).

## Dependency and code-analysis findings

Pull requests run Dependency Review and OSV-Scanner; the required `ready to merge` check includes both scans and a DCO sign-off check for every non-merge, non-bot commit. OSV-Scanner also runs a full dependency scan on pushes to `main` and weekly. Dependabot checks configured dependency ecosystems weekly. GitHub CodeQL default setup scans Go, JavaScript/TypeScript, Python and GitHub Actions on pushes, pull requests and weekly. An active repository ruleset requires CodeQL results for `main` and blocks High or Critical security alerts. CI checks Go dependency licenses against the project's allowlist. Ordinary linting is not a substitute for SAST.

For confirmed findings that are not blocked by an automated check:

- **Critical:** block merge and release until fixed or mitigated; target remediation within 7 calendar days.
- **High:** block merge and release until fixed or mitigated; target remediation within 30 calendar days.
- **Medium:** target remediation within 90 calendar days or before the next release that includes the affected component, whichever comes first.
- **Low:** assess and schedule through normal maintenance.

For dependency licenses, the Go dependency license check is a zero-tolerance merge gate: unknown or unapproved licenses must be removed or reviewed and added to the allowlist with a recorded decision before merge. Do not release with an unresolved unknown or unapproved dependency license. The automated license check currently covers Go dependencies, not npm packages or container images; review those licenses before adding or releasing them.

If a finding cannot meet its target, a maintainer records the rationale, owner, mitigation and review date in a linked issue or private advisory. A failing required CI check is not waived silently.

## Maintainer credentials and project secrets

- Store CI credentials only in the GitHub Actions secret store, scoped to the repository or environment that needs them. Prefer short-lived credentials and GitHub's OIDC federation where the service supports it.
- Grant access only to maintainers who need it for a defined project responsibility. Do not put credentials in source files, commits, issues, discussions, logs, build artifacts or public documentation.
- Keep local credentials outside the repository in an OS-protected store or an ignored local file. Never use production credentials for local development.
- Rotate long-lived credentials at least annually, and immediately after suspected exposure, loss of a maintainer's access, or a change in the system that uses them. Revoke credentials that are no longer needed.
- Report an exposed credential privately using the vulnerability reporting process above. Maintainers revoke or rotate it before discussing details publicly.
