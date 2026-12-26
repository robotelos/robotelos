---
id: DT-010
type: domain-term
title: Skill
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

# Skill

**Definition.** Versioned instruction text that may narrow the tools of a run.

**In context.** It is not code and not a capability. As built: Control-plane resources `skills`, `skill_versions`, `skill_version_tools`; service `Skills` (`api/proto/robotelos/controlplane/v1/skills.proto`); skills-slice.md.

**Distinguish from.** A [[DT-011-tool]] does something; a skill only tells the model how and when to use tools, and may narrow which ones it may call.
