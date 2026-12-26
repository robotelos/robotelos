---
type: metamodel
construct: projection
name: goal-coverage
aliases: [proj-goal-coverage]
reads:
  - {type: functional-requirement, fields: [stereotype, level, goal, lane]}
  - {type: goal, fields: [stereotype]}
output: matrix
anchor: story-mapping
---

# Projection: goal coverage

Objectives × epics and use cases, from [[relation.goal]]. An objective that no
requirement serves at all (no epic, use case, feature or story) is a gap. An
objective served only by features or stories is not a gap: its row names
them. A backbone epic with `goal: []` is a rule violation
([[rule.fr-traces-to-goal]]).
