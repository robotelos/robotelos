---
type: metamodel
construct: type
name: stakeholder
aliases: [type-stakeholder, STK]
prefix: STK
folder: wiki/stakeholders
label: Stakeholder
translations: {de: Stakeholder}
lifecycle: content
fields:
  - {name: aliases, kind: list, doc: "other names, incl. former titles"}
  - {name: role, kind: scalar}
  - {name: influence, kind: enum, values: [high, medium, low]}
  - {name: interest, kind: enum, values: [high, medium, low]}
  - {name: provides, kind: list, doc: "data this role supplies into the system — inbound context edges"}
  - {name: receives, kind: list, doc: "data this role gets from the system — outbound context edges"}
  - {name: nature, kind: enum, values: [person, organization], doc: "context-diagram shape"}
  - {name: context-role, kind: scalar, doc: "diagram label / merge key; `none` hides the node"}
anchors: [req42]
---

# Type: stakeholder

A simplified persona: goals, concerns, influence × interest. Stakeholders are also
the **human actors of the context diagram**: their `provides` / `receives` lists are
edges the [[projection.context-diagram]] reads, which is why human channels are *not*
external interfaces. Target of [[relation.primary-actor]], [[relation.shows]] and
[[relation.beneficiary]].

## Writing a page

- Title: the role or persona name, e.g. "Training provider".
- `aliases:` alternative names / user-category labels, e.g. "Backoffice"
- `translations:` optional: the name in other languages, e.g. {de: Schulungsanbieter}
- `role:` job title or system role
- `influence:` high | medium | low  (power to shape the system)
- `interest:` high | medium | low  (stake in the outcome)
- `provides:` data this role supplies INTO the system — inbound context edges
- `receives:` data this role gets FROM the system — outbound context edges
- `nature:` person | organization — context-diagram shape: person→actor symbol, organization→box
- `context-role:` context-diagram label / merge key; empty→title, shared value→merged node, 'none'→hidden
