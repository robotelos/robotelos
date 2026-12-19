---
id: DR-005
type: decision-record
title: "Secrets and credential encryption on AWS"
status: draft
created: 2026-12-08
updated: 2026-12-08
sources: ["[[raw/sources/SRC-002-robotelos-adrs-and-adr-index-2026-12-08]]"]
related: []
tags: [decision-record, adr-0005]
aliases: ["ADR 0005"]
kind: architecture
decided: 2026-11-13
decision-makers: []
consulted: []
informed: []
drivers: []
amends: []
superseded-by: []
---

# Secrets and credential encryption on AWS

> follows [[MADR]]. Mirrors robotelos [ADR 0005](https://github.com/robotelos/robotelos/blob/main/docs/adr/0005-aws-secrets-and-credential-encryption.md); the ADR is the authority (`custom/conventions.md`).

## Context and Problem Statement

Robotelos stores tenant credentials (keys and tokens that let an agent act for a customer) and platform secrets (database URLs, provider keys). Whoever can decrypt a tenant credential can act as the customer.

Details: [ADR 0005](https://github.com/robotelos/robotelos/blob/main/docs/adr/0005-aws-secrets-and-credential-encryption.md), section "Context".

## Considered Options

- One secret store for everything
- Three classes of secret in three stores, with the key authority in AWS KMS

The reasons for and against each are in [ADR 0005](https://github.com/robotelos/robotelos/blob/main/docs/adr/0005-aws-secrets-and-credential-encryption.md).

## Decision Outcome

Tenant credentials are stored in PostgreSQL as ciphertext with envelope encryption, keyed by AWS KMS, and only the engine's broker sees the plaintext, for one call. Platform secrets live in AWS Secrets Manager and reach pods through the External Secrets Operator.

- **robotelos status:** Proposed
- **Implemented:** no

## More Information

Status line of the ADR: Proposed. Drafted 2026-11-13 for the owner's decision to deploy Robotelos on AWS. Not accepted until the open questions below are answered and the spikes in ADR 0004 (decision 4) and this ADR (section "Spikes") have run against a real AWS account.
