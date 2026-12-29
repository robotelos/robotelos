---
id: EIF-005
type: external-interface
title: Secret and key backend
status: draft
created: 2026-12-08
updated: 2026-12-08
sources: ["[[raw/sources/SRC-007-robotelos-external-integrations-2026-12-08]]"]
related: ["[[CTX-001-robotelos-platform-scope]]", "[[DN-003-secret-store]]", "[[DR-005-secrets-and-credential-encryption-on-aws]]", "[[DR-016-openbao-as-a-portable-secrets-and-key-backend]]", "[[CC-002-the-engine-is-the-credential-broker]]"]
tags: [external-interface]
partner: "OpenBao, or AWS KMS and Secrets Manager"
tier: support
short-title: "Secret backend"
flows:
  - { data: "Wrap and unwrap data keys; sign and verify", direction: "outbound", format: "OpenBao Transit or AWS KMS API over HTTPS", trigger: "Storing or using a credential; issuing a grant or delegation", label: "keys" }
  - { data: "Wrapped keys, signatures, platform secrets", direction: "inbound", format: "HTTPS", trigger: "Reply to each request; secret sync at start-up", label: "secrets" }
---

# Secret and key backend

**Purpose.** Holds the keys that protect tenant credentials and signing keys, so a database copy alone reveals no secret.

**Flows.** Tenant credentials are stored in PostgreSQL as ciphertext; the backend only wraps and unwraps their data keys ([[DR-005-secrets-and-credential-encryption-on-aws]], [[DR-016-openbao-as-a-portable-secrets-and-key-backend]]). A deployment chooses OpenBao or AWS by configuration.

**Belongs to.** [[CTX-001-robotelos-platform-scope]]

> [!note] Open points
> None.
