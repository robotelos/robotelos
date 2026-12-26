---
id: DT-026
type: domain-term
title: Desired state
status: draft
created: 2026-12-08
updated: 2026-12-08
sources: ["[[raw/sources/SRC-002-robotelos-adrs-and-adr-index-2026-12-08]]"]
related: []
tags: [domain-term]
aliases: ["reconciler", "level-based"]
translations: {}
bounded-context: Delivery of releases
agreed: false
stereotype:
---

# Desired state

**Definition.** A record of what should be true (a spec), which a reconciler compares with what is true (a status) and acts on until they match, safe to repeat at any time.

**In context.** Rollouts, promotions and fleet sync are expressed this way instead of as one-off commands, so a lost message or a restart cannot leave the system wrong; the next pass corrects it ([[DR-017-control-plane-background-work-stays-on-postgresql-rows-no-ri]], [[DR-018-agent-rollouts-and-promotions-as-desired-state-resources]]).

**Distinguish from.** A command says "do this now"; desired state says "this should hold".
