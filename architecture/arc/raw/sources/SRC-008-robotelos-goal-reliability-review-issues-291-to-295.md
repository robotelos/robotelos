---
id: SRC-008
type: source
title: Robotelos goal reliability review (issues 291 to 295)
status: ingested
created: 2026-12-09
updated: 2026-12-09
tags: [source]
source-type: document
origin: https://github.com/robotelos/robotelos/issues/295
captured: 2026-12-09
sha256: bd138657fcc7cc9fd72c264e77566a3291da6d29411621205f82aaa429f2f9ba
ingested-pages: ["[[DT-031-stopped-work]]", "[[DT-032-plan-revision]]", "[[DT-033-concern]]", "[[FR-099-reliable-goal-outcomes]]", "[[FR-100-cancel-work-that-stopped]]", "[[FR-101-keep-every-promised-outcome-when-a-changed-fact-revises-the]]", "[[FR-102-revise-stopped-work-instead-of-starting-a-second-goal]]", "[[FR-103-decide-how-goals-react-to-the-world-without-a-message]]", "[[FR-104-rebook-a-confirmed-booking-that-the-provider-cancels]]", "[[FR-105-offer-a-rebooking-through-a-standing-concern-without-write-a]]", "[[FR-106-book-on-a-schedule-through-a-standing-concern]]", "[[QR-020-completion-only-on-evidence-of-the-full-objective]]", "[[QR-021-bounded-unattended-work]]", "[[QR-022-no-progress-detection-for-plan-revisions]]", "[[SOL-012-the-goal-manager-reconciles-supervises-and-verifies-goals-in]]", "[[RS-005-keep-the-taxi-when-the-restaurant-cancels-the-table]]", "[[RS-006-revise-the-same-goal-after-a-refusal]]", "[[RDM-001-abandon-of-paused-goal-work]]", "[[RDM-002-outcome-coverage-in-fact-change-revisions]]", "[[RDM-003-refusal-with-evidence-told-apart-from-other-failures]]", "[[RDM-004-revision-of-stopped-work-with-the-no-progress-check]]", "[[RDM-005-token-and-model-call-counting-in-the-ledger]]", "[[RDM-006-decision-on-reacting-to-external-state-changes]]", "[[BB-016-engine-role]]", "[[BB-018-goal-manager]]", "[[BB-019-task-planner]]"]
---

# Robotelos goal reliability review (issues 291 to 295)

A review of the goal-driven architecture of robotelos at `2e0c2d7`: the tracker [#295](https://github.com/robotelos/robotelos/issues/295) with the gap analysis and the order, and the issues [#291](https://github.com/robotelos/robotelos/issues/291) (abandon of paused goal work), [#292](https://github.com/robotelos/robotelos/issues/292) (outcome coverage in fact-change revisions), [#293](https://github.com/robotelos/robotelos/issues/293) (revision of stopped work) and [#294](https://github.com/robotelos/robotelos/issues/294) (decision on external state changes). No file in `raw/`: the sha256 is over the five issue bodies in the order 291 to 295, as fetched on 2026-12-09.

## Closing round
The capture ran without the human. The questions were returned to the session with a recommended answer each. None is answered, and no Issue is filed.

1. [[FR-102-revise-stopped-work-instead-of-starting-a-second-goal]], owner decision of #293: may the person resume a run that stopped after a refusal with evidence? → open. Recommended: yes, for refusals with evidence and unmet criteria only, recorded as an amendment of ADR 0002.
2. [[FR-103-decide-how-goals-react-to-the-world-without-a-message]], owner decision of #294: schedule scenario S34 now, or keep it parked? → open. Recommended: keep it parked until [[FR-102-revise-stopped-work-instead-of-starting-a-second-goal]] and token and call counting are built, then write the ADR.
3. [[FR-100-cancel-work-that-stopped]]: what happens when the person cancels work whose outcome stays unknown? → open. Recommended: abandon the goal, tell the person once that the effect may have happened, keep the outcome unknown and leave the run for an operator.
4. [[SOL-012-the-goal-manager-reconciles-supervises-and-verifies-goals-in]]: should robotelos record "no separate Goal Supervisor, deterministic reconciliation on the engine's step" as an ADR, so a decision record can mirror it? → open. Recommended: yes, as part of the ADR of #294.
5. [[DT-033-concern]]: is the Concern of #294 the same concept as the concern of the agent PRD, rule 3? → open. Recommended: one term with two kinds (context and trigger), settled in the ADR.
6. [[QR-020-completion-only-on-evidence-of-the-full-objective]]: is the proposed measure the bar? → open. Recommended: yes, checked by the scenarios of [[FR-101-keep-every-promised-outcome-when-a-changed-fact-revises-the]].
7. [[QR-021-bounded-unattended-work]]: which firing limit, horizon and call cap apply? → open. Recommended: leave open until the ADR. Keep `testable: false`.
8. [[RDM-005-token-and-model-call-counting-in-the-ledger]]: should token and call counting (D0, PI-0) get its own functional requirement? → open. Recommended: yes, when its issue is captured.
9. [[FR-100-cancel-work-that-stopped]] to [[FR-103-decide-how-goals-react-to-the-world-without-a-message]]: do implementation plans stay on the requirement pages? `implement.md` puts the plan in the pull request. → open. Recommended: keep them as drafts and move each into its pull request when the story is selected.
10. Priorities: [[FR-100-cancel-work-that-stopped]] and [[FR-101-keep-every-promised-outcome-when-a-changed-fact-revises-the]] Must, [[FR-102-revise-stopped-work-instead-of-starting-a-second-goal]] Should, [[FR-103-decide-how-goals-react-to-the-world-without-a-message]] to [[FR-106-book-on-a-schedule-through-a-standing-concern]] Could, from the issues' P1, P2, P3. → open. Recommended: accept.
11. Should the five issue texts be archived under `raw/ingested/`? → open. Recommended: yes, as one markdown file, with `origin:` updated.

## Decisions while grilling
- None by the human. Two flows became two runtime scenarios ([[RS-005-keep-the-taxi-when-the-restaurant-cancels-the-table]], [[RS-006-revise-the-same-goal-after-a-refusal]]), one page per flow.
