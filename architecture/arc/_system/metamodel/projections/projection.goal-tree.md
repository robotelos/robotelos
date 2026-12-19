---
type: metamodel
construct: projection
name: goal-tree
aliases: [proj-goal-tree]
reads:
  - {type: goal, fields: [stereotype, parent, short-title]}
  - {type: functional-requirement, fields: [stereotype, level, goal]}
output: tree
anchor: PAM
---

# Projection: goal tree

Vision → objectives from [[relation.parent]]; the goal/epic map on the functional-
requirements page extends it one level down through [[relation.goal]].
