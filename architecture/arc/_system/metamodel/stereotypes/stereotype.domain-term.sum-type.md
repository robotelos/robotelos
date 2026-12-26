---
type: metamodel
construct: stereotype
name: sum-type
extends: domain-term
fields: []
rules: []
anchors: []
---

# Stereotype: sum type

A term that is exactly one of several variants. Each variant is a structured term of its own whose `parent:` links to the sum type. It uses the shared structured fields of [[type.domain-term]]
(`parent`, `attributes`, `relationships`) and adds the Attributes and
Invariants sections to the page.
