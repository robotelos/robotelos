---
# Import adaptation (2026-12-28): `category` and `raised-by` held values that the metamodel does not allow (`traceability`, `capture of SRC-018`).
id: ISS-003
type: issue
title: Mirror ADRs 0041 to 0051 and 0058
status: resolved
created: 2026-12-27
updated: 2026-12-29
sources: ["[[raw/sources/SRC-018-robotelos-personal-assistant-adrs-and-scenario-plan-2026-12]]"]
related: []
tags: [issue]
severity: minor
kind: gap
category: architecture
raised-by:
owner:
resolved: 2026-12-29
---

# Mirror ADRs 0041 to 0051 and 0058

**What's unresolved.** The decision records mirror robotelos ADRs up to 0040 ([[DR-044-test-call-audio-is-recorded-only-at-the-simulated-caller-and]]) and the epic ADRs 0052 to 0057 and 0059 (DR-045 to DR-051). ADRs 0041 to 0051 and 0058 have no mirror.

**Affects.** The decision records of this wiki; any requirement those ADRs shape.

**Context / evidence.** The owner chose to mirror only the epic ADRs in this capture and to record the gap ([[raw/sources/SRC-018-robotelos-personal-assistant-adrs-and-scenario-plan-2026-12]], decisions while grilling 1). ADR 0058 was merged on robotelos main after the copy was planned.

**Options.**
1. Mirror them in one capture from `docs/adr/` — the decision records are complete again.
2. Mirror each when a requirement needs it — less work, the gap stays visible here.

**Resolution.** Resolved on 2026-12-29 by the owner: the pages of the decisions are generated from the ADRs, so there is no mirror to keep. Every ADR has an entry in `wiki/decisions/`, and `robotelos-arc lint` fails for an ADR without one.
