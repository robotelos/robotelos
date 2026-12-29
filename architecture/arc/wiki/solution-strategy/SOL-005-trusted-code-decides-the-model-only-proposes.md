---
id: SOL-005
type: solution-strategy
title: Trusted code decides, the model only proposes
status: draft
created: 2026-12-08
updated: 2026-12-15
sources: ["[[raw/sources/SRC-002-robotelos-adrs-and-adr-index-2026-12-08]]","[[raw/sources/SRC-005-robotelos-target-architecture-deployment-charts-and-binaries]]","[[raw/sources/SRC-011-purposeful-autonomy-platform-vision]]"]
related: ["[[GOAL-011-reliable-and-cost-efficient-agent-intelligence]]","[[GOAL-017-continuous-evidence-based-agent-improvement]]"]
tags: [solution-strategy]
drivers: ["[[QR-004-the-model-cannot-grant-authority]]", "[[QR-002-no-duplicated-or-guessed-external-effects]]"]
decisions: ["[[DR-022-two-execution-strategies-goal-task-and-react-separate-and-co]]", "[[DR-023-the-in-process-step-executor-and-the-harness-message-set-mod]]", "[[DR-026-react-on-the-operation-ledger-mapping-serving-connections-se]]", "[[DR-029-typed-ports-derivation-and-progressive-disclosure]]", "[[DR-030-measurement-and-the-small-model-benchmark-protocol]]", "[[DR-032-the-built-in-agent-is-a-platform-customer-the-engine-is-the]]"]
state: current
superseded-by:
---

# Trusted code decides, the model only proposes

> follows [[arc42]] (section 4)

**In short.** A language model may suggest what to do, but it never decides on its own. Ordinary, tested code checks every plan and every tool call against the agent's release and the user's rights before anything runs. Two ways of running an agent exist side by side, a planned one and a free tool loop, so they can be compared on the same tasks.

## Strategy

- The model proposes semantic work; deterministic code validates, admits, compiles and authorizes it → a model cannot grant capabilities or invent executable topology (PRD invariant 5).
- Two execution strategies, goal_task (planned, typed) and react (step loop), kept separate and comparable on the same tasks ([[DR-022-two-execution-strategies-goal-task-and-react-separate-and-co]], [[DR-023-the-in-process-step-executor-and-the-harness-message-set-mod]], [[DR-026-react-on-the-operation-ledger-mapping-serving-connections-se]]).
- Typed ports and derivation: inputs flow between tasks by type, revealed progressively to the model ([[DR-029-typed-ports-derivation-and-progressive-disclosure]]).
- Quality is measured, not assumed: a small-model benchmark protocol decides planner changes ([[DR-030-measurement-and-the-small-model-benchmark-protocol]]).
- The built-in assistant is an ordinary platform customer; the engine is the only goal authority ([[DR-032-the-built-in-agent-is-a-platform-customer-the-engine-is-the]]).

**Vision alignment.** Autonomous robotics inspires structured missions, semantic planning, reactive execution and feedback. These are engineering approaches, not business goals or mandatory algorithms. Evaluate alternatives at the same protected outcome-quality floor and measure cost per verified achieved goal. The accepted strategy boundaries and benchmark protocol remain unchanged.
