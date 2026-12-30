---
type: metamodel
construct: projection
name: concepts-applied
aliases: [proj-concepts-applied]
reads:
  - {type: crosscutting-concept, fields: [applies-to]}
output: list
---

# Projection: concepts applied

On a building block or deployment node page: the crosscutting concepts that
apply to it, that is every concept whose `applies-to` names the page. It is
the inverse of [[relation.applies-to]], read from the concepts, never stored on
the block or node. Concepts with an empty `applies-to` apply to the whole
system and are listed on the concepts view, not on every page.
