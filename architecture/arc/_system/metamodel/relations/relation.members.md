---
type: metamodel
construct: relation
name: members
field: members
direction: directed
semantics: association
edges:
  - {from: resource, to: stakeholder, cardinality: "0..*"}
---

# Relation: members

Links a team [[type.resource|resource]] to its members who have existing
[[type.stakeholder|stakeholder]] pages.
