---
id: STK-004
type: stakeholder
title: Tenant administrator
status: draft
created: 2026-12-08
updated: 2026-12-08
sources: ["[[raw/sources/SRC-001-robotelos-prd-2026-12-02]]", "[[raw/sources/SRC-003-robotelos-open-github-issues-2026-12-08]]"]
related: []
tags: [stakeholder]
aliases: []
translations: {}
role: "Tenant administrator"
influence: medium
interest: high
provides: []
receives: []
nature: person
context-role:
---

# Tenant administrator

**Snapshot.** A user role named in the PRD, section 2. Not yet described as a persona.

**Goals.**
- Configure agents, models, capabilities, policies, environments and rollout cohorts through versioned declarative resources.

**Concerns / pains.**
- Leaked or stale credentials that can't be revoked; resources that can't be deleted; another tenant seeing data. (derived from the open issues, [[raw/sources/SRC-003-robotelos-open-github-issues-2026-12-08]].)

**Interactions.** Rolls out what [[STK-003-agent-builder]] built; grants rights and credentials; relies on [[STK-005-operator]] to run the platform.
