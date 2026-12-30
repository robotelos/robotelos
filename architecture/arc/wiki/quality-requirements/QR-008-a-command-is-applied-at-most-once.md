---
id: QR-008
type: quality-requirement
title: "A command is applied at most once"
status: draft
created: 2026-12-08
updated: 2026-12-08
sources: ["[[raw/sources/SRC-006-robotelos-quality-documents-2026-12-08]]"]
related: []
tags: [quality-requirement]
dimensions: [reliable]
priority: must
testable: true
---

# A command is applied at most once

**Q42 dimensions.** Reliable.

**Scenario (Q42 quality scenario).** > follows [[Q42]]

- **Source.** A client retries a command after a lost acknowledgement.
- **Stimulus.** The same (sender, conversation, command_id) arrives twice.
- **Environment.** Any transport, duplicate delivery.
- **Response.** The second arrival returns the first receipt and changes nothing.
- **Measure.** 0 duplicate applications in the protocol store test suite (protocol/server/storetest).

Origin: robotelos fault-injection-strategy.md, invariants table.

**Applies to.** [[FR-015-send-idempotent-version-checked-commands-from-several-client]]
**Tensions.** None known.
