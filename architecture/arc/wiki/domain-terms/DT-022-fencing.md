---
id: DT-022
type: domain-term
title: Fencing
status: draft
created: 2026-12-08
updated: 2026-12-08
sources: ["[[raw/sources/SRC-002-robotelos-adrs-and-adr-index-2026-12-08]]"]
related: []
tags: [domain-term]
aliases: ["fence epoch", "epoch"]
translations: {}
bounded-context: Engine
agreed: false
stereotype:
---

# Fencing

**Definition.** The rule that only the current owner of a run may commit decisions for it: each claim of a run gets a new, higher epoch number from PostgreSQL, and a decision that carries an older epoch is rejected.

**In context.** It protects against two engine workers acting on the same run, for example after a worker paused, lost its [[DT-023-lease]] and came back. Decisions are fenced; recording a provider's result is not, so a late result is still kept ([[DR-002-engine-owned-progression-and-a-single-operation-ledger]]).

**Distinguish from.** A [[DT-023-lease]] says how long a claim lasts; the epoch says which claim is current.
