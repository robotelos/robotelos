---
id: DT-027
type: domain-term
title: Grant
status: draft
created: 2026-12-08
updated: 2026-12-08
sources: ["[[raw/sources/SRC-002-robotelos-adrs-and-adr-index-2026-12-08]]"]
related: []
tags: [domain-term]
aliases: ["task grant", "attenuation"]
translations: {}
bounded-context: Authorization
agreed: false
stereotype:
---

# Grant

**Definition.** A stored, checkable permission that lets a run act for a person: who it acts for, which actions on which resources, until when, and from which parent grant it was narrowed.

**In context.** A delegated run never inherits the full rights of the person who started it. Each sub-agent or task gets a narrower (attenuated) grant, and the grant is checked again in the engine's dispatch transaction, so a revoked right stops future steps ([[DR-031-delegated-identity-for-engine-calls-to-the-control-api-and-c]], [[DR-039-fine-grained-authorization-extend-the-native-model-no-relati]]).

**Distinguish from.** An account role says what a member may do in general; a grant says what one run may do now.
