---
id: EIF-012
type: external-interface
title: Container registry
status: draft
created: 2026-12-08
updated: 2026-12-08
sources: ["[[raw/sources/SRC-007-robotelos-external-integrations-2026-12-08]]"]
related: ["[[CTX-001-robotelos-platform-scope]]", "[[DR-041-release-versioning-and-publishing]]", "[[FR-006-run-robotelos-self-hosted]]"]
tags: [external-interface]
partner: "GitHub Container Registry (ghcr.io/robotelos)"
tier: supply
short-title: "Container registry"
flows:
  - { data: "Signed images and Helm charts of a release", direction: "inbound", format: "OCI", trigger: "Installation and upgrade", label: "images, charts" }
---

# Container registry

**Purpose.** Delivers the platform's own binaries to an installation.

**Flows.** Images are `ghcr.io/robotelos/<name>` and charts `oci://ghcr.io/robotelos/charts/<chart>` ([[DR-041-release-versioning-and-publishing]]). A self-hosted installation may mirror them into its own registry.

**Belongs to.** [[CTX-001-robotelos-platform-scope]]

> [!note] Open points
> None.
