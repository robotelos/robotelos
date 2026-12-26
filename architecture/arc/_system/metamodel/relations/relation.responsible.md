---
type: metamodel
construct: relation
name: responsible
field: responsible
direction: directed
semantics: actor
edges:
  - {from: roadmap-entry, to: stakeholder, cardinality: "0..1"}
  - {from: roadmap-entry, to: resource, cardinality: "0..1", note: "team resources only"}
---

# Relation: responsible

Who delivers the roadmap entry. An entry has at most one responsible party.
