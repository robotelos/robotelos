---
id: DT-013
type: domain-term
title: Rollout
status: draft
created: 2026-12-08
updated: 2026-12-08
sources: ["[[raw/sources/SRC-004-robotelos-glossary-docs-architecture-readme-md-2026-12-08]]"]
related: []
tags: [domain-term]
aliases: []
translations: {}
bounded-context: What an agent is made of
agreed: false
stereotype:
---

# Rollout

**Definition.** The desired state "this agent runs this version in this environment", including a candidate next to the stable release.

**In context.**  As built: Service `AgentRollouts` (`api/proto/robotelos/controlplane/v1/platform.proto`); ADR 0018; canary-and-blue-green-plan.md.

**Distinguish from.** A [[DT-012-release]] is what can run; a rollout says which release should run in which environment. A promotion moves a release from one environment to the next.
