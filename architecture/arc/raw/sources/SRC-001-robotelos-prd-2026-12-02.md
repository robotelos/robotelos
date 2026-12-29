---
id: SRC-001
type: source
title: Robotelos PRD (2026-12-02)
status: ingested
created: 2026-12-08
updated: 2026-12-08
tags: [source]
source-type: document
origin: raw/ingested/robotelos-PRD-2026-12-02.md
captured: 2026-12-08
sha256: a42eab3f9f6e26985939f80a7d27c8114b1d5499dbaf5b827ba7a16dc0961a05
ingested-pages: ["[[STK-002-customer-or-represented-party]]", "[[STK-003-agent-builder]]", "[[STK-004-tenant-administrator]]", "[[STK-005-operator]]", "[[STK-006-integrator]]", "[[DT-004-goal]]", "[[DT-005-conversation]]", "[[DT-006-agentoperation]]", "[[DT-007-taskresult]]", "[[CON-002-open-source-under-apache-2-0]]", "[[CON-003-self-hostable-with-no-vendor-operated-service-in-the-path]]", "[[CON-004-projections-never-become-command-authority]]", "[[CON-005-adapters-never-redefine-domain-state]]", "[[CON-006-go-control-plane-and-data-plane-on-postgresql]]", "[[QR-001-accepted-work-survives-restarts-and-lost-clients]]", "[[QR-002-no-duplicated-or-guessed-external-effects]]", "[[QR-003-tenant-isolation]]", "[[QR-004-the-model-cannot-grant-authority]]", "[[QR-005-executions-are-pinned-to-an-immutable-release]]", "[[CTX-001-robotelos-platform-scope]]", "[[DT-001-run]]", "[[DT-002-effect]]", "[[DT-003-task]]", "[[GOAL-001-durable-recoverable-agents-that-people-talk-to]]"]
---

# Robotelos PRD (2026-12-02)

Copy of `docs/PRD.md` from robotelos main (https://github.com/robotelos/robotelos/blob/main/docs/PRD.md); sections 1 to 4 captured (purpose, users, invariants, scope), sections 5 onward not yet.

## Closing round
1. AgentExecution or Run as the term for one execution? → Run, with AgentExecution as alias ([[DT-001-run]]).
2. PRD section 1 says the planes share PostgreSQL; ADR 0013 (accepted) separates the databases. Which holds? → ADR 0013; the PRD gets a docs fix in robotelos ([[CON-006-go-control-plane-and-data-plane-on-postgresql]]).
3. Agent-proposed measures for QR-001 to QR-005? → Keep as draft measures; mark testable once a suite checks each.
4. Which side wins on a conflict between robotelos docs and this wiki? → The robotelos docs, during the trial; recorded in `custom/conventions.md`.
5. What to capture next? → The robotelos ADRs.

## Decisions while grilling
- Grilling was done by the agent against the near-empty wiki; the human answered all questions in one closing round (2026-12-08).
