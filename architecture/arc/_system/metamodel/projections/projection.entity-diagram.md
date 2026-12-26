---
type: metamodel
construct: projection
name: entity-diagram
aliases: [proj-entity-diagram]
reads:
  - {type: domain-term, fields: [stereotype, parent, attributes, relationships, bounded-context]}
output: diagram
anchor: req42
---

# Projection: entity diagram

Classes are the stereotyped domain terms. Edges come from [[relation.relationships]] and sum-type parents.
