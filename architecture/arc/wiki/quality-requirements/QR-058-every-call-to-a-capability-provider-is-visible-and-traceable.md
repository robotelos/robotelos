---
id: QR-058
type: quality-requirement
title: "Every call to a capability provider is visible and traceable"
status: draft
local-authoring: true
created: 2026-12-30
updated: 2026-12-30
sources: ["[[raw/sources/SRC-020-several-providers-and-their-credentials-owner-conversation-2026-12-30]]"]
related: ["[[DR-071-several-providers-carry-out-one-capability]]", "[[DR-072-an-adapter-never-holds-a-provider-credential]]"]
tags: [quality-requirement]
dimensions: [operable]
priority: must
testable: true
---

# Every call to a capability provider is visible and traceable

**Q42 dimensions.** Operable.

**Scenario (Q42 quality scenario).** > follows [[Q42]]

- **Source.** An operator.
- **Stimulus.** Looks for why a booking failed or stayed unclear.
- **Environment.** Several providers and adapters, one of them of a third party.
- **Response.** One trace leads from the operation through the adapter to the provider call, and a Grafana dashboard shows calls, errors, duration and unknown outcomes per provider.
- **Measure.** In a test with two mock providers, one booking gives one connected trace with no span for the other provider, a lost answer raises the unknown count exactly once, and a planted token, ticket, guest name and phone number appear in no span, metric or log.

**Applies to.** [[FR-154-find-each-restaurant-once-and-keep-every-follow-up-with-its]]
**Tensions.** A provider label adds series per provider; a provider or third-party adapter may contribute nothing.
