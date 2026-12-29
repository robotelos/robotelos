---
id: CON-007
type: constraint
title: "Native IMS does not require a vendor AI platform"
status: draft
created: 2026-12-12
updated: 2026-12-12
sources: ["[[raw/sources/SRC-010-vendor-neutral-ims-assistant-issue-449]]"]
related: []
tags: [constraint]
category: technical
---

# Native IMS does not require a vendor AI platform

**Constraint.** Native IMS integration shall not require Mavenir, Rhino, any named proprietary TAS or AI platform, or a particular commercial IMS/MRF vendor. The operator must provision the service chain and supported media-control interfaces.

**Rationale / origin.** [Epic #449](https://github.com/robotelos/robotelos/issues/449); extends [[CON-003-self-hostable-with-no-vendor-operated-service-in-the-path]].

**Impact.** Standards-first profiles; optional provider adapters are permitted. No promise of universal interoperability without testing.
