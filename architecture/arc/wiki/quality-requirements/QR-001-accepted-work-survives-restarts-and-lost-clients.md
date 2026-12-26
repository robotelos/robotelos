---
id: QR-001
type: quality-requirement
title: Accepted work survives restarts and lost clients
status: draft
created: 2026-12-08
updated: 2026-12-08
sources: ["[[raw/sources/SRC-001-robotelos-prd-2026-12-02]]"]
related: []
tags: [quality-requirement]
dimensions: [reliable]
priority: must
testable: false
---

# Accepted work survives restarts and lost clients

**Q42 dimensions.** Reliable.

**Scenario (Q42 quality scenario).** > follows [[Q42]]

- **Source.** A Go process restart, a lost client connection or a worker crash.
- **Stimulus.** The data plane process is killed while a run has accepted work in progress.
- **Environment.** Normal operation, one or more replicas.
- **Response.** The run resumes from its last recorded Operation; it is neither restarted from scratch nor cancelled.
- **Measure.** Proposed: 0 accepted goals lost or restarted across the fault-injection suite.

> [!note] The measure is a draft, proposed by the agent and kept as such by the core maintainer ([[raw/sources/SRC-001-robotelos-prd-2026-12-02]], closing round Q3); set `testable: true` once a test suite checks it. The PRD states the rule without a threshold.

**Applies to.** [[FR-004-execute-work-durably-with-safe-effects]], [[FR-020-resume-accepted-work-after-a-process-restart]], [[FR-014-attach-a-client-to-a-running-conversation-with-snapshot-and]]
**Tensions.** [[QR-002-no-duplicated-or-guessed-external-effects]]: resuming work must never repeat an effect, so recovery waits for evidence instead of retrying.
