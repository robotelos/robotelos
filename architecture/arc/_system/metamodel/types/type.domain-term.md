---
type: metamodel
construct: type
name: domain-term
aliases: [type-domain-term, DT]
prefix: DT
folder: wiki/domain-terms
label: Domain term
translations: {de: Domänenbegriff}
lifecycle: content
fields:
  - {name: bounded-context, kind: scalar}
  - {name: agreed, kind: bool}
  - {name: stereotype, kind: enum, values: [entity, value-object, sum-type], required: false, doc: "empty for a plain term"}
  - {name: parent, kind: link-list, relation: parent, stereotypes: [entity, value-object, sum-type], doc: "a sum-type variant links to its sum type"}
  - {name: attributes, kind: structured-list, stereotypes: [entity, value-object, sum-type], doc: "{name, type, multiplicity, identifier}"}
  - {name: relationships, kind: structured-list, relation: relationships, stereotypes: [entity, value-object, sum-type], doc: "{to, label, kind, multiplicity}"}
anchors: [req42]
---

# Type: domain term

A definition records a meaning in the domain. A plain term has no stereotype
and uses this type's template alone. A term with a stereotype
([[stereotype.domain-term.entity|entity]],
[[stereotype.domain-term.value-object|value-object]],
[[stereotype.domain-term.sum-type|sum-type]]) also carries structure:
attributes and typed relationships. [[relation.related]] applies to all terms.

## Writing a page

- Title: the term itself, one canonical term per meaning and bounded context, e.g. "Training provider".
- **Definition** is one canonical sentence.
- **In context** says where this meaning applies.
- **Distinguish from** names related terms and how they differ.
- `translations:` is optional: the term in other languages, e.g.
  `{de: Schulungsanbieter}`.
- `attributes:` entries: `{name: <name>, type: <type>, multiplicity: "0..1", identifier: false}`.
- `relationships:` entries: `{to: "[[DT-...]]", label: <contains>, kind: composition, multiplicity: "1..*"}`.
  `kind` is association, aggregation, composition or generalization.
  Multiplicity applies at the target end and is left out for generalization.
  A structured term can refer to itself, except through generalization.
