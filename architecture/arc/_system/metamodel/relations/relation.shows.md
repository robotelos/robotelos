---
type: metamodel
construct: relation
name: shows
aliases: [rel-shows]
field: shows
direction: directed
semantics: depicts
inverse: shown-in
edges:
  - {from: diagram, to: any, cardinality: "0..*"}
---

# Relation: shows

The pages a [[type.diagram|diagram]] shows: the stakeholders, requirements,
terms or blocks that appear in it. The inverse view, "shown in", tells an
agent which diagrams to update when it changes a page. Inspect reports a
diagram whose `updated` date is older than that of a page it shows.
