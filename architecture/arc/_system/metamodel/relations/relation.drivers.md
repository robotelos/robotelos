---
type: metamodel
construct: relation
name: drivers
aliases: [rel-drivers]
field: drivers
direction: directed
semantics: rationale
inverse: addressed-by
edges:
  - {from: decision-record, to: goal, cardinality: "0..*"}
  - {from: decision-record, to: functional-requirement, cardinality: "0..*"}
  - {from: decision-record, to: quality-requirement, cardinality: "0..*"}
  - {from: decision-record, to: constraint, cardinality: "0..*"}
  - {from: building-block, to: goal, cardinality: "0..*"}
  - {from: building-block, to: functional-requirement, cardinality: "0..*"}
  - {from: building-block, to: quality-requirement, cardinality: "0..*"}
  - {from: building-block, to: constraint, cardinality: "0..*"}
  - {from: solution-strategy, to: goal, cardinality: "0..*"}
  - {from: solution-strategy, to: functional-requirement, cardinality: "0..*", note: "functional requirements refined from this strategy"}
  - {from: solution-strategy, to: quality-requirement, cardinality: "0..*"}
  - {from: solution-strategy, to: constraint, cardinality: "0..*"}
  - {from: crosscutting-concept, to: quality-requirement, cardinality: "0..*"}
  - {from: crosscutting-concept, to: constraint, cardinality: "0..*"}
---

# Relation: drivers

"This architecture element rests on or answers that requirement." The bridge
from architecture to requirements, deliberately lightweight: optional, no
coverage rule. The inverse, *addressed by*, is projected onto the requirement pages
([[projection.addressed-by]]). On a decision record it is the linked form of MADR's
"Decision Drivers"; the body section keeps the prose.
