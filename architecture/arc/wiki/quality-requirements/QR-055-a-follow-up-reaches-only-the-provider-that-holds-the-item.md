---
id: QR-055
type: quality-requirement
title: "A follow-up reaches only the provider that holds the item"
status: draft
local-authoring: true
created: 2026-12-30
updated: 2026-12-30
sources: ["[[raw/sources/SRC-020-several-providers-and-their-credentials-owner-conversation-2026-12-30]]"]
related: ["[[DR-071-several-providers-carry-out-one-capability]]"]
tags: [quality-requirement]
dimensions: [reliable, safe]
priority: must
testable: true
---

# A follow-up reaches only the provider that holds the item

**Q42 dimensions.** Reliable, safe.

**Scenario (Q42 quality scenario).** > follows [[Q42]]

- **Source.** A customer.
- **Stimulus.** Asks to change or cancel a booking.
- **Environment.** Two services offer the same capability.
- **Response.** The request goes to the service that holds the booking, or to none.
- **Measure.** Zero calls at any other service in every test run, including after an unclear outcome and after the pin of the booking service was removed.

**Applies to.** [[FR-154-find-each-restaurant-once-and-keep-every-follow-up-with-its]]
**Tensions.** A booking whose service is gone cannot be cancelled through the assistant.
