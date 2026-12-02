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

The maintainers read reports on a best-effort basis and acknowledge them when they do. There is no response-time commitment. If a report is accepted, we work on a fix with you through the private advisory and agree on disclosure before publishing it.

Reports about the handling of credentials, tenant isolation, authorization and fencing are in scope. Reports about a dependency are welcome; the fix is usually an update of that dependency.
