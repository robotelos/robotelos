---
type: metamodel
construct: projection
name: whitebox
aliases: [proj-whitebox]
reads:
  - {type: building-block, fields: [parent, uses]}
  - {type: external-interface, fields: []}
output: diagram
anchor: arc42
---

# Projection: white box

A block's inner structure: its children as boxes, their [[relation.uses]] dependencies
as arrows, external interfaces they use as neighbour boxes. Never stored.
