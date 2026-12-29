---
id: ISS-001
type: issue
title: "Align agent delivery ADRs with owner direction"
status: open
created: 2026-12-12
updated: 2026-12-15
sources: ["[[raw/sources/SRC-013-dependency-aware-agent-delivery]]"]
related: []
tags: [issue]
severity: major
kind: question
category: architecture
raised-by:
owner:
resolved: null
---

# Align agent delivery ADRs with owner direction

**What's unresolved.** The owner rejected independent credential/connection rollout. The authoritative robotelos ADR 0032 and secrets design still describe it. Do not silently rewrite the mirror or mark that direction implemented.

**Affects.** [[DR-034-mcp-connection-changes-roll-out-on-the-connection-with-versi]], [[SOL-007-immutable-releases-delivered-as-desired-state]], [[SOL-015-dependency-aware-agent-progressive-delivery]], [[CON-010-one-logical-agent-rollout-mechanism]].

**Context / evidence.** [[raw/sources/SRC-013-dependency-aware-agent-delivery]]; [ADR 0032](https://github.com/robotelos/robotelos/blob/main/docs/adr/0032-connection-rollout-and-versioned-credentials.md); [implementation issue 450](https://github.com/robotelos/robotelos/issues/450).

**Options.** Review [proposed ADR 0046](https://github.com/robotelos/robotelos/blob/8a2e832ae41dc6bee5f94ee9d8574819fe608c37/docs/adr/0046-effective-revisions-for-agent-delivery.md), then amend ADRs 0013/0018/0032 and the secrets design in robotelos and refresh their mirrors. The previous option was to keep independent rollouts.

**Resolution.** Owner direction is settled; authority synchronization remains open. No new wiki-only decision record.
