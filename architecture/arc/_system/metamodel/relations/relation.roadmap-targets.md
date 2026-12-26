---
type: metamodel
construct: relation
name: roadmap-targets
field: targets
direction: directed
semantics: assignment
edges:
  - {from: roadmap-entry, to: functional-requirement, cardinality: "0..*"}
  - {from: roadmap-entry, to: building-block, cardinality: "0..*"}
---

# Relation: roadmap targets

Links planned work to the requirements or building blocks it delivers. On a
release entry, a requirement target assigns the whole FR or the named `slice`
to that release. A non-release entry can reference the same FR for planning.
