---
id: DT-012
type: domain-term
title: Release
status: draft
created: 2026-12-08
updated: 2026-12-08
sources: ["[[raw/sources/SRC-004-robotelos-glossary-docs-architecture-readme-md-2026-12-08]]"]
related: []
tags: [domain-term]
aliases: ["AgentRelease"]
translations: {}
bounded-context: What an agent is made of
agreed: false
stereotype:
---

# Release

**Definition.** The immutable, compiled form of one agent version, addressed by digest, that the data plane serves.

**In context.** It pins the strategy and every resolved resource. As built: `releases.SchemaVersion = 4` (`runtime/controlplane/releases/compile.go`); package `releasestore`; ADR 0013.

**Distinguish from.** An agent version is the editable source; a release is its compiled, frozen form. A [[DT-013-rollout]] decides which release runs where. In the API, "AgentRelease" is the numbered record around a release.
