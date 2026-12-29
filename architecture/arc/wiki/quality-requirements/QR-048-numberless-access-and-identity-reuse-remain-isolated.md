---
id: QR-048
type: quality-requirement
title: "Numberless access and identity reuse remain isolated"
status: draft
created: 2026-12-17
updated: 2026-12-17
sources: ["[[raw/sources/SRC-016-carrier-multimedia-communications]]"]
related: ["[[QR-032-call-audio-and-private-agent-data-remain-authorized]]","[[QR-046-personalization-is-isolated-and-reproducible]]"]
tags: [quality-requirement]
dimensions: [secure, reliable]
priority: must
testable: true
---

# Numberless access and identity reuse remain isolated

**Q42 dimensions.** secure, reliable.

**Scenario (Q42 quality scenario).** > follows [[Q42]]
- **Source.** Operator, customer and independent test harness.
- **Stimulus.** Revoke a web grant, expire and reassign a temporary IMS identity, replay stale requests and attempt access from another same-tenant principal and tenant.
- **Environment.** Qualified web/native/pool profiles with concurrent sessions and delayed provider effects.
- **Response.** Fail closed, invalidate old tokens and bindings, quarantine allocations until old registrations/dialogs and effects settle.
- **Measure (proposed).** Zero unauthorized grants, media admitted after local gate closure, cross-principal disclosures/effects or incompatible overlapping identity allocations in all mandatory adversarial runs. Report revocation-to-gate and confirmed cleanup separately.

**Applies to.** [[FR-143-enable-numberless-web-and-app-access]], [[FR-146-preserve-authorized-context-across-communication-links]].
**Tensions.** [[QR-032-call-audio-and-private-agent-data-remain-authorized]], [[QR-046-personalization-is-isolated-and-reproducible]].

> [!note] Profile-specific budgets and baselines require review before a carrier claim.
