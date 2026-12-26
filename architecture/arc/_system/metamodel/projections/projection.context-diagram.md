---
type: metamodel
construct: projection
name: context-diagram
aliases: [proj-context-diagram]
reads:
  - {type: external-interface, fields: [partner, short-title, tier, flows, status]}
  - {type: stakeholder, fields: [provides, receives, nature, context-role]}
  - {type: context, fields: [kind]}
output: diagram
anchor: req42
---

# Projection: context diagram

Projected from edges, never stored: EIF `flows` for systems, STK `provides` /
`receives` for human roles. Deprecated interfaces are drawn nowhere. "No drift by
construction" — inspect only checks that the edges are consistent.
