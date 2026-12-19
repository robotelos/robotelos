---
id: DT-002
type: domain-term
title: Effect
status: draft
created: 2026-12-08
updated: 2026-12-08
sources: ["[[raw/sources/SRC-001-robotelos-prd-2026-12-02]]"]
related: ["[[DT-001-run]]", "[[DT-003-task]]"]
tags: [domain-term]
aliases: []
translations: {}
bounded-context: Data plane engine
agreed: false
stereotype:
---

# Effect

**Definition.** A change outside the platform caused by a capability or tool
call, whose outcome is `APPLIED`, `NOT_APPLIED` or `UNKNOWN`.

**In context.** PRD invariant 6 (https://github.com/robotelos/robotelos/blob/main/docs/PRD.md): every consequential external write has
a stable idempotency identity and a reconciliation path, and an ambiguous
outcome stays `UNKNOWN`. As built, an Effect is a capability Operation with its
outcome and has no table of its own (glossary, https://github.com/robotelos/robotelos/blob/main/docs/architecture/README.md).

**Distinguish from.** The Operation that records it, and the customer-visible
TaskResult.

> [!warning] Contested
> The PRD treats Effect as its own identity and lifecycle; the implementation
> folds it into the Operation ledger. Whether that is enough is open.
