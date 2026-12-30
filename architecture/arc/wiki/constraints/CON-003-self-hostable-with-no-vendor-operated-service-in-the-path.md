---
id: CON-003
type: constraint
title: Self-hostable with no vendor-operated service in the path
status: draft
created: 2026-12-08
updated: 2026-12-08
sources: ["[[raw/sources/SRC-001-robotelos-prd-2026-12-02]]"]
related: []
tags: [constraint]
category: organizational
---

# Self-hostable with no vendor-operated service in the path

**Constraint.** An organization can run the whole platform on infrastructure it controls, with its own PostgreSQL, identity provider, secret store, model providers, MCP servers and Kubernetes cluster. A hosted offering is the same software, never a different product.

**Rationale / origin.** PRD sections 1 and 4.

**Impact.** Every external dependency needs a self-hosted option; no feature may require a vendor-operated service.
