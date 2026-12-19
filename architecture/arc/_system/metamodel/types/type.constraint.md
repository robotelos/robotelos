---
type: metamodel
construct: type
name: constraint
aliases: [type-constraint, CON]
prefix: CON
folder: wiki/constraints
label: Constraint
translations: {de: Randbedingung}
lifecycle: content
fields:
  - {name: category, kind: enum, values: [technical, organizational, legal, political, economic]}
anchors: [req42]
---

# Type: constraint

req42 section 07: a limit on the solution space imposed from outside. Shared with
arc42 (commons section C3).

A rule such as a prohibition on paid third-party services belongs here.
Use [[type.resource|R4 (Resources & Teams)]] for resources available to the
project, including its budget and fixed project deadlines.

## Writing a page

- Title: the limit in a few words, e.g. "Runs offline on a laptop".
