---
id: DR-016
type: decision-record
title: "OpenBao as a portable secrets and key backend"
status: draft
created: 2026-12-08
updated: 2026-12-08
sources: ["[[raw/sources/SRC-002-robotelos-adrs-and-adr-index-2026-12-08]]"]
related: []
tags: [decision-record, adr-0016]
aliases: ["ADR 0016"]
kind: architecture
decided: 2026-11-17
decision-makers: []
consulted: []
informed: []
drivers: ["[[CON-003-self-hostable-with-no-vendor-operated-service-in-the-path]]"]
amends: []
superseded-by: []
---

# OpenBao as a portable secrets and key backend

> follows [[MADR]]. Mirrors robotelos [ADR 0016](https://github.com/robotelos/robotelos/blob/main/docs/adr/0016-openbao-as-portable-secrets-backend.md); the ADR is the authority (`custom/conventions.md`).

## Context and Problem Statement

[[DR-005-secrets-and-credential-encryption-on-aws]] chose AWS, which doesn't fit on-premises or multi-cloud installations.

Details: [ADR 0016](https://github.com/robotelos/robotelos/blob/main/docs/adr/0016-openbao-as-portable-secrets-backend.md), section "Context".

## Considered Options

- AWS only
- HashiCorp Vault
- OpenBao as an additional backend

The reasons for and against each are in [ADR 0016](https://github.com/robotelos/robotelos/blob/main/docs/adr/0016-openbao-as-portable-secrets-backend.md).

## Decision Outcome

OpenBao is an additional key backend, chosen by configuration at start-up, and AWS stays correct for AWS deployments. Tenant credentials keep the same structure: ciphertext in PostgreSQL and wrapped data keys, with OpenBao's Transit engine as the key authority.

- **robotelos status:** Proposed
- **Implemented:** partly

## More Information

Status line of the ADR: Proposed, 2026-11-17. Raised by a maintainer in a design conversation; not reviewed. It amends, and does not replace, ADR 0005. Numbered 0016 because the branch `claude/robotelos-go-prd-plan-review-c5ae6c` already uses 0008 to 0015; renumber again if that changes.
