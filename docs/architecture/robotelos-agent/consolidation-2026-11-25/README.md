# Working reports of the architecture consolidation of 2026-11-25

> Status: HISTORICAL (record) | 2026-11-25 | Index of six working reports copied into the repository so that the ADRs and documents that cite them have a target. The reports are not maintained; nothing here is a decision.

On 2026-11-25 the architecture and the documentation of the agent platform were consolidated. Five read-only reports were written
first, the documents were rewritten from them, and a final review checked the result. ADRs 0019 to 0030 and several documents
cite these reports as evidence ("report A, finding B3", "report D, card D9"). They are kept here for that reason only.

How to read them:

- **They are records, not authorities.** A decision is in the ADR, a design in the target architecture or the design document named below, a number in the measurement design or the ledger. Where a report and one of those disagree, the report is out of date.
- **Statements about the code are true for the commit each report names** (`aef46532` or `e286e104` of branch `feat/goal-agent-unified`), and many were read, not run. Line numbers are those of that commit.
- **Numbers in report C were transcribed from extracted page text** of papers and of the owner's book. They need a spot check against the source before anyone relies on one.
- The reports recommend; the owner decided. Some recommendations were rejected or changed (for example card D12 of report D). The decisions are in the ADRs.
- The text is unchanged except for two things: the banner under each title, and local machine paths, which were replaced by `<worktree>`, `<main checkout>` and `<user>`.

| Report | What it is | Where its content lives now |
|---|---|---|
| [A-doc-audit.md](A-doc-audit.md) | Audit of the 104 documents under `docs/`: inventory, one authority per concept, inconsistencies (B1 to B9, M0 to M23, C1 to C6), proposed structure | [`docs/README.md`](../../../README.md), [`docs/architecture/README.md`](../../README.md), the banners, [CLEANUP-MARKED-FOR-DELETION.md](../CLEANUP-MARKED-FOR-DELETION.md) |
| [B-sdk-and-core-docs.md](B-sdk-and-core-docs.md) | Review of the SDK design and the core documents against the Control Plane: statement table, implementation gaps, architectural deficiencies | [ROBOTELOS-AGENT-SDK-DESIGN.md](../ROBOTELOS-AGENT-SDK-DESIGN.md), [ROBOTELOS-AGENT-ARCHITECTURE.md](../ROBOTELOS-AGENT-ARCHITECTURE.md) sections 12 and 13, [ROBOTELOS-AGENT-CURRENT-STATE.md](../ROBOTELOS-AGENT-CURRENT-STATE.md) |
| [C-research-evidence.md](C-research-evidence.md) | The research evidence for the Goal Manager, Task Planner and Behavior Tree design: sources, strength of each finding, risk of transfer, corrections of earlier attributions | [ADR 0027](../../../adr/0027-typed-ports-derivation-and-progressive-disclosure.md), [DESIGN-DETERMINISTIC-PLANNING.md](../DESIGN-DETERMINISTIC-PLANNING.md) |
| [D-deterministic-planning.md](D-deterministic-planning.md) | The deterministic planning mechanisms as built, and improvement cards D0 to D12 | [DESIGN-DETERMINISTIC-PLANNING.md](../DESIGN-DETERMINISTIC-PLANNING.md), [PLANNING-IMPROVEMENTS-ROADMAP.md](../PLANNING-IMPROVEMENTS-ROADMAP.md), [PLANNING-IMPROVEMENTS-TASKS.md](../PLANNING-IMPROVEMENTS-TASKS.md) |
| [E-measurement.md](E-measurement.md) | Measurement and deterministic end-to-end test design: inventory, metric catalog, benchmark protocol for small and edge models | [`../../measurement-design.md`](../../measurement-design.md), [ADR 0028](../../../adr/0028-measurement-and-the-small-model-benchmark-protocol.md), [ROBOTELOS-AGENT-E2E-SCENARIOS.md](../ROBOTELOS-AGENT-E2E-SCENARIOS.md) part 2 |
| [FINAL-REVIEW.md](FINAL-REVIEW.md) | The final review of the consolidated documents: blockers, major and minor findings, the traceability matrix, the claims checked against the code | The fixes are in the documents it names; the owner's answers are in the ADRs |
