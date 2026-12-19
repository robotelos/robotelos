---
id: QR-040
type: quality-requirement
title: "Confidential deployment metadata"
status: draft
created: 2026-12-12
updated: 2026-12-15
sources: ["[[raw/sources/SRC-013-dependency-aware-agent-delivery]]"]
related: []
tags: [quality-requirement]
dimensions: [secure, safe]
priority: must
testable: true
---

# Confidential deployment metadata

**Quality goal / stakeholder benefit.** Tenants can manage and audit their deployments without exposing credential values or another tenant's dependency graph.

**Q42 dimensions.** Secure, Safe.

**Scenario (Q42 quality scenario).** > follows [[Q42]]

- **Source.** Authorized administrator, unauthorized tenant caller and telemetry emitter.
- **Stimulus.** An authorized administrator inspects a credential update; an unauthorized tenant requests the same revision, binding or impact history; a failure exercises logging and telemetry paths with planted test credentials in the input.
- **Environment.** Multi-tenant control API, CLI, UI, MCP, control database, fleet snapshots, candidate locks, audit records and error paths.
- **Response.** Only authorized non-secret metadata and version references are returned. Secret values remain within the authorized fleet engine trust zone. Tenant and environment authorization is enforced, and diagnostics redact secrets.
- **Measure (acceptance targets).**
  - 0 planted plaintext credential values or reusable authentication material exposed in control database records, manifests, fleet snapshots, logs, audit, errors or unauthorized API responses.
  - 0 successful unauthorized cross-tenant dependency graph, impact or revision reads or writes.
  - 0 candidate revisions containing secret values or hashes derived directly from those values; 0 secret-bearing URL components or authentication headers copied into metadata.

In the first MCP binding slice, endpoint configuration accepts an address without userinfo, query or fragment. A later extension needs an explicit contract for any allowed non-secret URL parameters. Test both rejected input and redaction of accepted transport addresses in diagnostics.

**Applies to.** [[FR-117-version-and-lock-agent-dependencies]], [[FR-118-identify-agents-affected-by-dependency-changes]], [[FR-123-revoke-credentials-without-a-rollout]], [[FR-125-inspect-and-control-dependency-updates]].
**Related quality scenarios.** [[QR-003-tenant-isolation]], [[QR-014-no-secrets-or-payloads-in-telemetry]], [[QR-038-dependency-provenance-is-auditable-without-secret-values]].
**Tensions.** Audit detail and diagnosability must respect least privilege, redaction and retention.

> [!note] Specializes existing tenant isolation and telemetry constraints to deployment metadata and dependency discovery; does not replace those broader requirements. These are target measures, not measured results. See [[ISS-002-confirm-effective-revision-and-quality-targets]] for open thresholds and decisions.
