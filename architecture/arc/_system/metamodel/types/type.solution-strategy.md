---
type: metamodel
construct: type
name: solution-strategy
aliases: [type-solution-strategy, SOL]
prefix: SOL
folder: wiki/solution-strategy
label: Solution strategy
translations: {de: Lösungsstrategie}
lifecycle: content
fields:
  - {name: drivers, kind: link-list, relation: drivers, doc: "the goals, functional and quality requirements, and constraints the strategy answers"}
  - {name: decisions, kind: link-list, relation: shaped-by, doc: "the decision records it summarises — linked, never restated"}
  - {name: state, kind: enum, values: [outdated, current, planned, target], doc: "outdated = historical, no longer in use; current = in use today; planned = decided, not built yet; target = the intended end state; empty = target"}
  - {name: superseded-by, kind: link, relation: superseded-by, doc: "on a replaced page: its successor"}
anchors: [arc42]
---

# Type: solution strategy

arc42 section 4: a short, motivated summary of the fundamental decisions —
technology, top-level decomposition, how key quality goals are met, relevant
organisational choices. One page per `state`: a current and a target strategy
are two pages, the old one `superseded-by:` the new. The decisions live in
[[type.decision-record]] pages; this page links them in [[relation.shaped-by]] and
explains why they fit together, it never restates them.

## Writing a page

- Title: the system's name, e.g. "Systems42"; there is one strategy per system.
- `drivers:` `[[FR-...]]`, `[[QR-...]]`, `[[GOAL-...]]`, `[[CON-...]]` the strategy answers
- `decisions:` `[[DR-...]]` it summarises (link, never restate)
- `state:` outdated | current | planned | target; empty = target
- `superseded-by:` `[[SOL-...]]` on a replaced page: its successor
