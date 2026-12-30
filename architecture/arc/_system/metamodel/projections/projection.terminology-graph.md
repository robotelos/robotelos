---
type: metamodel
construct: projection
name: terminology-graph
aliases: [proj-terminology-graph]
reads:
  - {type: domain-term, fields: [related, relationships, parent, stereotype, agreed, status, aliases]}
output: graph
anchor: req42
---

# Projection: terminology graph

All domain terms are core nodes. Filter the graph by edge kind to inspect links or model structure.
