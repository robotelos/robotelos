---
type: metamodel
construct: type
name: roadmap-entry
aliases: [RDM]
prefix: RDM
folder: wiki/roadmap
label: Roadmap entry
translations: {de: Roadmap-Eintrag}
lifecycle: content
fields:
  - {name: kind, kind: enum, required: true, values: [deliverable, release]}
  - {name: release-key, kind: scalar, doc: "exact stable identifier for a release, independent of title and delivery timing"}
  - {name: target-date, kind: scalar, doc: "planned delivery as YYYY-MM-DD, YYYY-MM, YYYY-Qn or YYYY; empty if open"}
  - {name: responsible, kind: link, relation: responsible, doc: "optional stakeholder or team resource accountable for delivery"}
  - {name: targets, kind: structured-list, relation: roadmap-targets, doc: "{to, slice?}: functional requirements or building blocks, using one type per entry"}
  - {name: uses, kind: link-list, relation: uses, doc: "resources this delivery draws on"}
anchors: [req42]
---

# Type: roadmap entry

One planned deliverable in R5 (Roadmap). Its targets are functional requirements
or architecture building blocks. The entry can name one responsible person or
team. Use a link when a stakeholder or team resource exists, or name the party
in prose. `uses` links the resources the entry draws on.

## Writing a page

- Title: name the deliverable, e.g. "June release". Describe what is delivered in the body.
- Use `kind: release` and a unique `release-key` for a release, e.g. `"2027-06"`. Keep its key when the title or timing changes. Use `kind: deliverable` for other entries.
- Quote `target-date` to preserve precision (e.g. `"2027-06-30"`, `"2027-06"`, `"2027-Q3"`, or `"2028"`). Order by the first day of the period, retaining the precision when displaying it. Entries with open timing come last.
- Each `targets` item has `to`, a wikilink to the requirement or building block. A release assigns a whole FR at a level its stereotype declares directly implementable, or a separately implementable slice. For a Cockburn use case, name `slice: main` for its main flow or `slice: 1a` for a directly numbered extension. Use one item per slice.
- To move a release assignment, edit its roadmap entry. A whole FR and its slices, or the same scope twice, cannot be assigned across releases. Only release entries assign FRs to releases.
