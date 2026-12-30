---
id: DT-023
type: domain-term
title: Lease
status: draft
created: 2026-12-08
updated: 2026-12-08
sources: ["[[raw/sources/SRC-002-robotelos-adrs-and-adr-index-2026-12-08]]"]
related: []
tags: [domain-term]
aliases: []
translations: {}
bounded-context: Engine
agreed: false
stereotype:
---

# Lease

**Definition.** The time-limited claim an engine worker holds on a run while it processes it; 75 seconds by default, set at the claim.

**In context.** If a worker dies, its lease runs out and another worker may claim the run with a new epoch ([[DT-022-fencing]]). An Operation found half-dispatched after a re-claim is marked UNKNOWN ([[DT-030-unknown-outcome]]), never retried blindly ([[DR-026-react-on-the-operation-ledger-mapping-serving-connections-se]]).

**Distinguish from.** [[DT-022-fencing]] decides whose decisions count; the lease decides when a claim may be taken over.
