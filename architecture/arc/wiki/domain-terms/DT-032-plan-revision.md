---
id: DT-032
type: domain-term
title: Plan revision
status: draft
created: 2026-12-09
updated: 2026-12-09
sources: ["[[raw/sources/SRC-008-robotelos-goal-reliability-review-issues-291-to-295]]"]
related: []
tags: [domain-term]
aliases: ["revision", "replan"]
translations: {}
bounded-context: Engine
agreed: false
stereotype:
---

# Plan revision

**Definition.** A change of the plan of a running [[DT-004-goal]] that keeps the goal's identity and every step that already took effect.

**In context.** A revision starts from the person's own words ("forget the taxi") or from a changed fact (the restaurant cancels the table). The [[BB-019-task-planner]] plans only what is still needed, and the goal's criteria become those of the revised plan. A [[DT-001-run]] may be revised twice. The person may make the goal smaller. A revision from a changed fact may not ([[FR-101-keep-every-promised-outcome-when-a-changed-fact-revises-the]], [[QR-020-completion-only-on-evidence-of-the-full-objective]]).

**Distinguish from.** A fallback, where the [[BB-020-behavior-tree]] tries the next choice the plan already holds, with no new plan. A new request, which creates a second goal.
