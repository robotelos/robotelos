---
type: metamodel
construct: type
name: diagram
aliases: [type-diagram, DIA]
prefix: DIA
old-prefixes: [ACT]
folder: wiki/diagrams
label: Diagram
translations: {de: Diagramm}
lifecycle: content
fields:
  - {name: diagram-type, kind: enum, values: [activity, state, sequence, class, component, flowchart, mindmap, other], required: true, doc: "what kind of diagram the block draws"}
  - {name: syntax, kind: enum, values: [plantuml, mermaid], required: true, doc: "the language of the one fenced block in the body"}
  - {name: shows, kind: link-list, relation: shows, doc: "the pages this diagram shows, of any type"}
anchors: [req42]
---

# Type: diagram

req42 section 05, Supporting Models: a diagram written in a text syntax, so an
agent can change it when the pages it shows change. The body holds a short
description and **exactly one** fenced block (` ```plantuml ` or
` ```mermaid `) whose language matches `syntax:`. No binary images.

A diagram serves every section. It names the pages it shows in [[relation.shows]],
and when an agent changes one of them it updates the diagram in the same
commit. A diagram never draws what a projection already shows (context
diagram, entity diagram, white box, sequence diagram, deployment diagram, goal
tree): those stay projections, and inspect raises an Issue on a duplicate.

A diagram lives only on a diagram page. An FR, or a page of any other type,
gets its diagram through the diagram's `shows:`, and the dashboard draws the
diagram on that page under "Shown in". A diagram block in the body of another
page stays a code block, and inspect reports it.

`ACT` is an old prefix of this type: the activity models ACT-001 to ACT-005
became diagrams and kept their IDs, as use cases kept `UC` when they became
functional requirements. New diagrams take `DIA`.

## Writing a page

- Title: what the diagram shows, as a noun phrase, e.g. "Order checkout flow".

Exactly one diagram block, in the language `syntax:` names. Never draw what a projection already shows (context, entity diagram, white box, sequence, deployment, goal tree).

- `shows:` `[[...]]` the pages this diagram shows, of any type
