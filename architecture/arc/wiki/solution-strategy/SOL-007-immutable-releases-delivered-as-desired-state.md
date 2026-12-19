---
id: SOL-007
type: solution-strategy
title: Immutable releases delivered as desired state
status: draft
created: 2026-12-08
updated: 2026-12-15
sources: ["[[raw/sources/SRC-002-robotelos-adrs-and-adr-index-2026-12-08]]","[[raw/sources/SRC-005-robotelos-target-architecture-deployment-charts-and-binaries]]","[[raw/sources/SRC-013-dependency-aware-agent-delivery]]"]
related: []
tags: [solution-strategy]
drivers: ["[[QR-005-executions-are-pinned-to-an-immutable-release]]", "[[CON-003-self-hostable-with-no-vendor-operated-service-in-the-path]]"]
decisions: ["[[DR-018-agent-rollouts-and-promotions-as-desired-state-resources]]", "[[DR-033-version-retention-unused-old-versions-are-purged-by-a-housek]]", "[[DR-034-mcp-connection-changes-roll-out-on-the-connection-with-versi]]", "[[DR-041-release-versioning-and-publishing]]", "[[DR-043-web-console-distribution-next-js-server-static-export-or-go]]"]
state: current
superseded-by:
---

# Immutable releases delivered as desired state

> follows [[arc42]] (section 4)

**In short.** An agent version is compiled into a frozen release that never changes. Where each release runs is declared as desired state and reconciled, like Kubernetes objects, so rollbacks are a matter of pointing back to an older release. The platform's own binaries are versioned and published the same reproducible way.

## Strategy

- An agent version compiles to an immutable, content-addressed release; rollouts and promotions are [[DT-026-desired-state|desired-state]] resources reconciled per fleet ([[DR-018-agent-rollouts-and-promotions-as-desired-state-resources]]).
- Connections roll out on the connection, with versioned credentials; unused old versions are purged by housekeeping ([[DR-034-mcp-connection-changes-roll-out-on-the-connection-with-versi]], [[DR-033-version-retention-unused-old-versions-are-purged-by-a-housek]]).
- The platform itself is versioned from the git tag and published with GoReleaser as signed GHCR images and OCI Helm charts ([[DR-041-release-versioning-and-publishing]]).
- The web console keeps its Next.js server; a Go-served static build only on stated triggers ([[DR-043-web-console-distribution-next-js-server-static-export-or-go]], proposed).

> [!note] Target direction changed on 2026-12-12: the owner wants connection and credential versions to be agent dependencies and one AgentRollout. See [[SOL-015-dependency-aware-agent-progressive-delivery]] and [[ISS-001-align-agent-delivery-adrs-with-owner-direction]]. The proposed [ADR 0046](https://github.com/robotelos/robotelos/pull/452) is not yet merged. This page still reflects the existing robotelos authority pending ADR alignment.
