---
type: metamodel
construct: stereotype
name: use-case
aliases: [Cockburn, "Use case"]
title: Cockburn use case
summary: "Multi-step interactions with successful alternatives and failure paths, written as Cockburn-style use cases on the goal levels kite, sea and fish."
extends: functional-requirement
levels: [kite, sea, fish]
implementable-levels: [sea, fish]
slice-format: cockburn
delivery-states: [partial, implemented, outdated, removed]
fields:
  - {name: primary-actor, kind: link, relation: primary-actor, required: true, doc: "stakeholder whose goal the use case is"}
  - {name: scope-building-block, kind: link, relation: scope-building-block, required: true, doc: "exactly one building block, or the context for a whole-system use case"}
---

# Stereotype: Cockburn use case

Multi-step interactions with successful alternatives and failure paths,
written as Cockburn-style use cases on the goal levels kite, sea and fish. Its
template replaces the whole body.

## Writing a page

- Title: the primary actor's goal, as a verb phrase, e.g. "Place an order".
- Title: the primary actor's goal as verb + object. New pages get `FR-NNN`
  IDs; migrated use cases keep their `UC-NNN` IDs.
- At Kite level, include an extension only if it changes the Kite's outcome,
  the next user goal or a handoff between goals. Keep a retry in the use case
  that handles it when the Kite continues with the same handoff. Number each
  extension after its main-flow step.
- At sea and fish level, Agile features and stories may also refine this use
  case. The dashboard lists them under "Realized by".
- History is optional and always last.

## Derive use cases during Capture

Use the source and recorded human clarifications as evidence for which use
cases to draft. A Kite needs an overarching goal and enough of the interaction
to summarize it. A Sea use case needs a distinct user goal, its primary actor
and an observable outcome. Either level can stand on its own if the evidence
supports that level alone. If it is unclear whether to create a use case or
which level applies, ask in the initial grilling pass. Draft that use case
only once the evidence supports the decision.

When the evidence supports both levels, capture the Kite and its supported Sea
use cases in the same run. Reuse an existing Sea use case with the same actor,
goal and scope. Link new or reused Sea cases to the Kite in `parent:`.
Summarize the overall interaction and handoffs in the Kite. Put detailed steps
in the use case that owns the goal.

In Sea-level main flows and extensions, name who acts in each step. Show the
user's actions, the system's observable responses and any supporting actor's
actions in the order they occur. Use consecutive steps for the same actor when
the interaction calls for it. Include interface details only when the evidence
specifies them.

Use the main flow for a typical successful path. At each step, check for
successful alternatives and failures. Draft the paths and guarantees supported
by the source and the existing wiki. Number each extension after the step where
it branches. Record its condition, the handling and where the flow resumes or
ends as far as the evidence supports them.

Keep branch details in the use case that owns their handling. A Kite extension
links to any Sea or Fish case that describes the detailed handling.

After drafting the supported flow, ask the human about unresolved behavior of
that draft in the Capture closing round. Record confirmed answers with their
provenance and link any questions left open from the affected draft as Issues.

During [implementation or verification](../../workflows/implement.md), derive
acceptance tests from the main flow, extensions and guarantees. Set up each
test using the applicable preconditions and the conditions of the path it
exercises. Check the observable outcomes and the guarantees for that exit.
