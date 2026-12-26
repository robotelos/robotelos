---
type: metamodel
construct: type
name: functional-requirement
aliases: [type-functional-requirement, FR]
prefix: FR
folder: wiki/functional-requirements
label: Functional requirement
translations: {de: Funktionale Anforderung}
lifecycle: content
default-stereotype: agile
stereotypes-open: true
fields:
  - {name: stereotype, kind: enum, values: [agile, use-case, ears, prose], required: true, doc: "writing form and level vocabulary. The product stereotypes; on this open type a project stereotype under custom/stereotypes/ is valid too. An explicit choice, else default_stereotypes.functional-requirement in wiki.yaml, else default-stereotype"}
  - {name: level, kind: scalar, required: true, doc: "one of the stereotype's levels; independent of graph depth"}
  - {name: parent, kind: link-list, relation: parent, doc: "coarser item(s); several allowed, so the hierarchy is a graph"}
  - {name: building-blocks, kind: link-list, relation: concerns, doc: "building blocks this requirement concerns; assignment, set at capture"}
  - {name: priority, kind: enum, values: [Must, Should, Could, "Won't"], doc: "MoSCoW"}
  - {name: lane, kind: enum, values: [backbone, platform, display], doc: "story-map lane"}
  - {name: order, kind: int, doc: "narrative order within the lane"}
  - {name: goal, kind: link-list, relation: goal, doc: "goals served; [] = explicit enabler"}
  - {name: delivery, kind: enum, values: [partial, implemented, outdated, removed], doc: "optional implementation state on directly implementable levels; absent means no delivery record"}
  - {name: delivery-checked, kind: timestamp, doc: "optional ISO 8601 check timestamp; Git derives the implementation baseline from the commit that changes either delivery field"}
anchors: [MoSCoW, req42]
---

# Type: functional requirement

req42 section 04, **one functional-requirement type** whose stereotype brings
the levels, the extra fields and the whole body:
[[stereotype.functional-requirement.agile|agile]],
[[stereotype.functional-requirement.use-case|use-case]],
[[stereotype.functional-requirement.ears|ears]] or
[[stereotype.functional-requirement.prose|prose]]. This type has no body of
its own. The hierarchy is the `parent` relation, independent of level; the
story map, ranked backlog and goal coverage are projections. Renamed from
"Product Backlog item" in the 2026 edition of req42.

`stereotypes-open: true`: a project may add its own stereotypes for this type.
A project stereotype has the same form as the product's: a page under
`custom/stereotypes/` and a template under `custom/templates/<language>/`.
They stay the project's, and sync never touches them. Their names are valid
values of `stereotype:` next to the product's.

- Direct delivery fields are optional and may appear only on levels declared
  implementable by their stereotype. Git history derives the latest baseline
  from a committed `implemented` or `partial` record; an `outdated` state
  preserves that prior baseline.
- `goal: []` is a statement, not an omission: the item is an enabler
  ([[projection.goal-coverage]]).
- `parent:` may cross stereotypes in one case: an Agile feature or story may
  refine a use case at level `sea` or `fish` (a slice of its flows). An epic
  never names a use case, and a kite-level use case takes no Agile children.
  The use case's page shows what realizes it; it is projected, never stored.

## Writing a page

- Title: see the stereotype's page.
- `parent:` is a graph and may skip levels.
- Title language: the wiki's ubiquitous language (AGENTS.md).
- Leave `delivery` and `delivery-checked` blank: only an Implement run sets
  them, and only on levels the stereotype lists in `implementable-levels`.
