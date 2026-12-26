---
type: metamodel
construct: type
name: decision-record
aliases: [type-decision-record, DR]
prefix: DR
folder: wiki/decisions
label: Decision record
translations: {de: Entscheidung}
lifecycle: content
fields:
  - {name: aliases, kind: list, doc: "former IDs, e.g. ADR-0012"}
  - {name: kind, kind: enum, values: [architecture, business, undefined], doc: "`undefined` only when genuinely unclear"}
  - {name: decided, kind: date, doc: "when the decision was taken, not when the page was written"}
  - {name: decision-makers, kind: list, doc: "optional: who decided"}
  - {name: consulted, kind: list, doc: "optional: whose advice was sought"}
  - {name: informed, kind: list, doc: "optional: who was told"}
  - {name: drivers, kind: link-list, relation: drivers, doc: "the requirements this decision rests on (MADR Decision Drivers, linked)"}
  - {name: amends, kind: link-list, relation: amends}
  - {name: superseded-by, kind: link-list, relation: superseded-by, doc: "set together with status: deprecated"}
anchors: [MADR]
---

# Type: decision record

A choice among named alternatives that is **cross-cutting**, **expensive to
reverse** and **a real choice** — all three tests from [[MADR]]. A standing rule
or wanted capability is a requirement (FR, QR, CON) instead; a field addition,
rename or naming convention is a `CHANGELOG.md` entry. `kind: architecture`
records are the arc42 section 9 slice; both kinds live in commons section C6.

## Writing a page

- Title: the decision, as an active statement, e.g. "Diagrams use PlantUML or Mermaid".

A decision record passes all three tests in [[MADR]]: cross-cutting, expensive to reverse, a real choice among named alternatives. A standing rule or wanted capability is a requirement (FR, QR, CON) instead; a field addition, rename or naming convention is a CHANGELOG.md entry. When unsure, ask the human.

- `related:` `[[FR-...]]`, `[[QR-...]]`, `[[CON-...]]`, `[[DT-...]]`, other `[[DR-...]]`
- `aliases:` former IDs, e.g. ADR-0012
- `kind:` architecture | business | undefined (only when genuinely unclear)
- `decided:` when the decision was taken (not when the page was written)
- `decision-makers:` optional: names of the people who decided ([[MADR]])
- `consulted:` optional: names of the people whose advice was sought
- `informed:` optional: names of the people who were told
- `drivers:` `[[GOAL-...]]`, `[[FR-...]]`, `[[QR-...]]`, `[[CON-...]]` this decision rests on
- `amends:` `[[DR-...]]` whose points this record changes
- `superseded-by:` `[[DR-...]]` successor; set together with status: deprecated
