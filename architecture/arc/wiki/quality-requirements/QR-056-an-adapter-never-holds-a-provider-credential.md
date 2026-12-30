---
id: QR-056
type: quality-requirement
title: "An adapter never holds a provider credential"
status: draft
local-authoring: true
created: 2026-12-30
updated: 2026-12-30
sources: ["[[raw/sources/SRC-020-several-providers-and-their-credentials-owner-conversation-2026-12-30]]"]
related: ["[[DR-073-an-adapter-never-holds-a-provider-credential]]"]
tags: [quality-requirement]
dimensions: [secure]
priority: must
testable: true
---

# An adapter never holds a provider credential

**Q42 dimensions.** Secure.

**Scenario (Q42 quality scenario).** > follows [[Q42]]

- **Source.** A faulty or hostile adapter.
- **Stimulus.** Tries to read, keep or choose a credential.
- **Environment.** An adapter carries out a capability for a person or an installation.
- **Response.** It gets a ticket for one operation; the gateway attaches the token.
- **Measure.** No token or partner key in the adapter's input, memory or logs, and zero provider calls for another person's account or booking, a shared partner key included, in the attack tests of the gateway.

**Applies to.** [[FR-110-use-third-party-credentials-only-through-trusted-call-adapters]]
**Tensions.** One more component on the path of a call.
