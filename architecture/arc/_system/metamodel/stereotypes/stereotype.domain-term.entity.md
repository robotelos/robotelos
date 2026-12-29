---
type: metamodel
construct: stereotype
name: entity
extends: domain-term
fields:
  - {name: source-of-truth, kind: scalar, doc: "the system that owns the entity's data"}
rules:
  - "at least one attribute is an identifier"
anchors: []
---

# Stereotype: entity

A domain term with an identity of its own: two entities with the same
attributes are still two things. It keeps the plain term's sections and adds
its structure after them.

## Writing a page

- **Identity** says what identifies the entity; mark its attributes
  `identifier: true`. Only an entity has identifier attributes.
- `source-of-truth:` names the system that owns the entity's data.
- **Invariants / rules** are business rules that always hold.
