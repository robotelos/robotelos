---
type: metamodel
construct: type
name: runtime-scenario
aliases: [type-runtime-scenario, RS]
prefix: RS
folder: wiki/runtime-scenarios
label: Runtime scenario
translations: {de: Laufzeitszenario}
lifecycle: content
fields:
  - {name: steps, kind: structured-list, relation: steps, doc: "ordered interactions {from, to, message, note?}; from/to link a building block, external interface, deployment node or stakeholder"}
  - {name: realizes, kind: link-list, relation: realizes, doc: "the functional requirement this scenario carries out"}
  - {name: decisions, kind: link-list, relation: shaped-by, doc: "the decision records behind this flow"}
  - {name: state, kind: enum, values: [outdated, current, planned, target], doc: "outdated = historical, no longer in use; current = in use today; planned = decided, not built yet; target = the intended end state; empty = target"}
  - {name: superseded-by, kind: link, relation: superseded-by, doc: "on a replaced page: its successor"}
anchors: [arc42]
---

# Type: runtime scenario

arc42 section 6: how the parts interact in one architecturally relevant
scenario — an important use case, a critical external interface, start-up,
an error case. A representative selection, not completeness. The `steps` are
the model; the sequence diagram is a [[projection.sequence-diagram|projection]],
never drawn. The requirements view of the same flow is the
FR; [[relation.realizes]] links it instead of repeating it. A step between blocks without a [[relation.uses]] edge is flagged by
[[rule.runtime-matches-uses]].

## Writing a page

- Title: what happens, as a verb phrase, e.g. "Capture a source".

The sequence diagram is projected from `steps:` — never draw it here.

- `steps:` in order: - {from: "`[[STK-...]]`", to: "`[[BB-...]]`", message: "…", note: "optional"}
- `realizes:` `[[FR-...]]` / `[[ACT-...]]` this scenario carries out
- `decisions:` `[[DR-...]]` behind this flow
- `state:` outdated | current | planned | target; empty = target
- from/to: `[[BB-...]]`, `[[EIF-...]]`, `[[DN-...]]` or `[[STK-...]]` (drawn as actor)
- `superseded-by:` `[[RS-...]]` on a replaced page: its successor
