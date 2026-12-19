---
type: metamodel
construct: relation
name: uses
aliases: [rel-uses]
field: uses
direction: directed
semantics: dependency
inverse: used-by
edges:
  - {from: building-block, to: building-block, cardinality: "0..*"}
  - {from: building-block, to: external-interface, cardinality: "0..*", note: "a neighbour system, drawn outside the white box"}
  - {from: roadmap-entry, to: resource, cardinality: "0..*", note: "resources the delivery draws on"}
---

# Relation: uses

A dependency on something needed. For building blocks, these are the arrows of
the [[projection.whitebox]] and of the level-1 overview. For roadmap entries,
they link the resources needed for a delivery.
