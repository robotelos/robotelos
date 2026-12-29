---
id: DT-029
type: domain-term
title: Broker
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

# Broker

**Definition.** The single component through which a run reaches the outside world with a credential: it decrypts the credential for exactly one call and never hands it to the model or the agent code.

**In context.** It sits in the engine for tenant credentials ([[DR-005-secrets-and-credential-encryption-on-aws]]); party connections use a control-plane broker ([[DR-040-party-access-to-agents]]). How a delegated user credential reaches an MCP server is still open ([[DR-027-delegated-credentials-for-mcp-servers-broker]]).

**Distinguish from.** An [[DT-017-execution-provider]] runs a call; the broker supplies the secret for it.
