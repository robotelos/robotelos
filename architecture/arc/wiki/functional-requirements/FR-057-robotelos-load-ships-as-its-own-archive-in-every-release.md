---
id: FR-057
type: functional-requirement
title: Robotelos-load ships as its own archive in every release
status: draft
created: 2026-12-08
updated: 2026-12-08
sources: ["[[raw/sources/SRC-003-robotelos-open-github-issues-2026-12-08]]"]
related: []
tags: [functional-requirement, issue-140]
stereotype: agile
level: story
parent: ["[[FR-010-script-the-platform-from-the-cli]]"]
building-blocks: []
priority: Should
lane: platform
order:
goal: []
delivery:
delivery-checked:
---

# Robotelos-load ships as its own archive in every release

## Story

As a [[STK-003-agent-builder|agent builder]] I want **the load-test tool shipped as its own archive in every release**, so that **I can measure an installation under load without building from source**.

Issue: [robotelos#140](https://github.com/robotelos/robotelos/issues/140).

**Acceptance criteria.** > follows [[acceptance-criteria]]

- Given the branch is merged, when sh scripts/release-smoke_test.sh runs, then the happy path downloads 40 assets (18 archives, 18 SBOMs, checksums.txt, its bundle, two installers) and passes.
- (negative) Given a fixture draft in which one robotelos-load archive or its SBOM is missing, when the smoke test runs, then it fails and names the missing asset. Verify that the existing fixtures cover this; add the case if not.
- Given the branch is merged, when sh scripts/release-gate_test.sh runs, then a change under protocol/cmd/ requires the release gate.
- (negative) Given a change under protocol/ outside cmd/, when the gate test runs, then it is not treated as a release gate file. Verify that the existing fixtures cover this; add the case if not.
- Given the branch is merged, when go test ./protocol/cmd/robotelos-load/ runs, then TestVersionFlagPrintsTheStamp passes: --version prints a line starting "robotelos-load " with "(commit ", exits 0 and writes nothing to stderr.
- Given the branch is merged, when go test ./internal/architecture/ runs, then it passes with the load-main component and its exception.
- Given a release snapshot on a runner with GoReleaser and syft (after merge), when make release-snapshot runs, then dist/ holds robotelos-load archives for six targets, each with a .sbom.json, and checksums.txt lists every one of them.
- Given the snapshot from 7, when a reviewer runs sha256sum -c checksums.txt, then it passes for the robotelos-load archives too.

## Hierarchy

- **Parent:** [[FR-010-script-the-platform-from-the-cli]].
- **Children:** none.

> [!note] Open points
> Owner decisions still open in the issue, if any, are not copied here.

## History
