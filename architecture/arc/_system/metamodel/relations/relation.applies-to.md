---
type: metamodel
construct: relation
name: applies-to
aliases: [rel-applies-to]
field: applies-to
direction: directed
semantics: association
inverse: concepts-applied
edges:
  - {from: crosscutting-concept, to: building-block, cardinality: "0..*"}
  - {from: crosscutting-concept, to: deployment-node, cardinality: "0..*"}
---

# Relation: applies to

The blocks and nodes a crosscutting concept governs. Empty means the whole
system. The inverse is projected onto their pages as "Concepts applied"
([[projection.concepts-applied]]).
