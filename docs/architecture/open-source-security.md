<!-- SPDX-FileCopyrightText: 2026 Robotelos contributors -->
<!-- SPDX-License-Identifier: Apache-2.0 -->

# Open source security checks

> Status: PROPOSED | 2026-11-25 | This proposal is not the authority for repository security settings. Current checks are described below and verified against workflows and the GitHub ruleset.

Security checks run from the start of development and are layered so each finds
a different class of issue:

| Check | Workflow or setting | Purpose | Cadence |
|---|---|---|---|
| OpenSSF Scorecard | `.github/workflows/scorecard.yml` | Repository security practices and supply-chain signals; publishes SARIF | Push to `main`, weekly |
| Dependency Review | `.github/workflows/ci.yml` | Reviews dependency changes and blocks new vulnerable dependencies | Pull requests |
| OSV-Scanner | `.github/workflows/ci.yml`, `.github/workflows/osv-scanner.yml` | PR delta scan gates `ready to merge`; full dependency scan uploads SARIF | Pull requests; push to `main`; weekly |
| DCO sign-off | `.github/workflows/ci.yml` | Requires an author sign-off on every non-merge, non-bot commit in a pull request | Pull requests |
| CodeQL | GitHub CodeQL default setup and the `CodeQL security findings` ruleset | Static source analysis; merge protection blocks High or Critical security alerts on `main` | Push, pull request, weekly |
| govulncheck | `.github/workflows/ci.yml` | Reachability-aware Go vulnerability analysis | CI on pushes and pull requests |
| Dependency license check | `.github/workflows/license.yml` | Checks Go dependency licenses against the project's allowlist | Push to `main`, pull requests |
| Dependabot | `.github/dependabot.yml` | Update proposals for configured dependency ecosystems | Weekly |

GitHub Actions use least-privilege permissions. Locally managed actions and
reusable workflows are pinned to full commit SHAs.

The required `ready to merge` check includes Dependency Review, OSV-Scanner
and DCO validation for pull requests. The repository ruleset requires CodeQL
results for the default branch and blocks High or Critical security alerts.
These automated checks do not replace review of each finding's impact and
remediation. Keep private vulnerability reports in GitHub's reporting channel
as described in `SECURITY.md`.
