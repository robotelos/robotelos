---
id: EIF-004
type: external-interface
title: Identity provider
status: draft
created: 2026-12-08
updated: 2026-12-08
sources: ["[[raw/sources/SRC-007-robotelos-external-integrations-2026-12-08]]"]
related: ["[[CTX-001-robotelos-platform-scope]]", "[[DN-002-identity-provider]]", "[[DR-007-web-architecture-and-identity]]", "[[QR-003-tenant-isolation]]"]
tags: [external-interface]
partner: "OIDC identity provider, Keycloak by default"
tier: support
short-title: "Identity provider"
flows:
  - { data: "Sign-in redirect and token request", direction: "outbound", format: "OpenID Connect", trigger: "A person signs in to the console or CLI", label: "sign-in" }
  - { data: "ID and access tokens, signing keys (JWKS)", direction: "inbound", format: "JWT, JWKS over HTTPS", trigger: "Sign-in, and key refresh when verifying tokens", label: "tokens" }
---

# Identity provider

**Purpose.** Proves who a person is, so Robotelos never stores passwords ([[DR-007-web-architecture-and-identity]]).

**Flows.** The control plane, the gateway, the MCP server and the fleet intake verify tokens against the provider's issuer and keys. Robotelos maps the verified identity to its own accounts and roles; authorization stays in Robotelos.

**Belongs to.** [[CTX-001-robotelos-platform-scope]]

> [!note] Open points
> None.
