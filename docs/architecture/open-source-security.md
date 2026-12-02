<!-- SPDX-FileCopyrightText: 2026 Robotelos contributors -->
<!-- SPDX-License-Identifier: Apache-2.0 -->

# Open source security checks

> Status: PROPOSED | 2026-11-25 | Not a description of what runs. Verified: `govulncheck` (`.github/workflows/ci.yml`) and `.github/dependabot.yml` exist; the workflows `scorecard.yml`, `osv-scanner.yml` and `codeql.yml` and the file `SECURITY.md` it names do not exist on this branch.

Security checks run from the start of development and are layered so each finds
a different class of issue:

| Check | Workflow | Purpose | Cadence |
|---|---|---|---|
| OpenSSF Scorecard | `.github/workflows/scorecard.yml` | Repository security practices and supply-chain signals; publishes SARIF | Push to `main`, weekly, manual |
| OSV-Scanner | `.github/workflows/osv-scanner.yml` | Vulnerable dependencies across Go and JavaScript lockfiles; PR delta and full scans | PR, push to `main`, weekly |
| CodeQL | `.github/workflows/codeql.yml` | Static source analysis for Go and TypeScript/JavaScript | PR, push to `main`, weekly |
| govulncheck | `.github/workflows/ci.yml` | Reachability-aware Go vulnerability analysis | CI |
| Dependabot | `.github/dependabot.yml` | Update proposals for Go modules, pnpm dependencies, and GitHub Actions | Weekly |

GitHub Actions use least-privilege permissions. Actions in locally managed
workflows are pinned to full commit SHAs and Dependabot tracks their updates.
OSV-Scanner is called as an upstream reusable workflow using its documented
versioned release reference.

The checks report findings; they do not replace review of the issue, affected
code path, or remediation. Scorecard's branch-protection result depends on
GitHub repository settings and cannot be configured from this source tree.
Configure required reviews and status checks in the GitHub repository ruleset
before relying on CI as a merge gate. Keep private vulnerability reports in
GitHub's private reporting channel as described in `SECURITY.md`.
