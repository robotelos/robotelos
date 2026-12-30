---
id: QR-003
type: quality-requirement
title: Tenant isolation
status: draft
created: 2026-12-08
updated: 2026-12-08
sources: ["[[raw/sources/SRC-001-robotelos-prd-2026-12-02]]"]
related: []
tags: [quality-requirement]
dimensions: [secure]
priority: must
testable: false
---

# Tenant isolation

**Q42 dimensions.** Secure.

**Scenario (Q42 quality scenario).** > follows [[Q42]]

- **Source.** A request carrying another tenant's identifier in a request field.
- **Stimulus.** The request reads or writes tenant-owned rows.
- **Environment.** Any API or protocol adapter.
- **Response.** Tenant identity comes from authenticated server context; row security denies access to another tenant's rows.
- **Measure.** Proposed: 0 cross-tenant rows readable in the row-security test suite.

> [!note] The measure is a draft, proposed by the agent and kept as such by the core maintainer ([[raw/sources/SRC-001-robotelos-prd-2026-12-02]], closing round Q3); set `testable: true` once a test suite checks it. The PRD states the rule without a threshold.

**Applies to.** [[FR-005-isolate-tenants-and-authorize-every-access]], [[FR-022-deny-cross-tenant-reads-writes-replay-and-subscriptions]]
**Tensions.** None known.
