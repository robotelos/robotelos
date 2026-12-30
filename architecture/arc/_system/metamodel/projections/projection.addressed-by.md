---
type: metamodel
construct: projection
name: addressed-by
aliases: [proj-addressed-by]
reads:
  - {type: decision-record, fields: [drivers]}
  - {type: building-block, fields: [drivers]}
  - {type: solution-strategy, fields: [drivers]}
  - {type: crosscutting-concept, fields: [drivers]}
output: list
---

# Projection: addressed by

The inverse of [[relation.drivers]] on a goal, use case, functional requirement,
quality requirement or constraint: which decisions, building blocks, solution strategies and crosscutting
concepts answer it.
