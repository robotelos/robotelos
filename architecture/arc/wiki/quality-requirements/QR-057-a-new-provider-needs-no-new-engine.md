---
id: QR-057
type: quality-requirement
title: "A new provider needs no new engine"
status: draft
local-authoring: true
created: 2026-12-30
updated: 2026-12-30
sources: ["[[raw/sources/SRC-020-several-providers-and-their-credentials-owner-conversation-2026-12-30]]"]
related: ["[[DR-071-several-providers-carry-out-one-capability]]"]
tags: [quality-requirement]
dimensions: [flexible, operable]
priority: should
testable: true
---

# A new provider needs no new engine

**Q42 dimensions.** Flexible, operable.

**Scenario (Q42 quality scenario).** > follows [[Q42]]

- **Source.** An operator.
- **Stimulus.** Adds a provider for a capability that exists.
- **Environment.** A running installation.
- **Response.** The adapter is deployed by itself; the catalog and a release name it.
- **Measure.** No new version and no restart of the engine. A target: today the engine reads its allowed addresses at start.

**Applies to.** [[FR-153-use-several-booking-services-as-one]]
**Tensions.** A new capability still needs a new version of the product.
