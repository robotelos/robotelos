---
type: metamodel
construct: type
name: external-interface
aliases: [type-external-interface, EIF]
prefix: EIF
folder: wiki/external-interfaces
label: External interface
translations: {de: Externe Schnittstelle}
lifecycle: content
fields:
  - {name: partner, kind: scalar, doc: "the neighbouring SYSTEM; human roles are stakeholders, not EIFs"}
  - {name: tier, kind: enum, values: [supply, support, demand, core-operations], required: false, doc: "band of the diagram"}
  - {name: short-title, kind: scalar, doc: "short node label"}
  - {name: flows, kind: structured-list, doc: "{data, direction, format, trigger, label} — one per data flow; the context-diagram edges"}
anchors: [req42]
---

# Type: external interface

One neighbour system per node; its `flows` are the edges of the
[[projection.context-diagram]]. Both directions of a neighbour draw one line.

## Writing a page

- Title: the neighbouring system's name, e.g. "Payment provider".
- `related:` `[[CTX-...]]` it belongs to, `[[FR-...]]`, `[[DT-...]]`, `[[STK-...]]`
- `partner:` the neighbouring system on the other side. An external interface is for real external systems; human roles carry their flows on the stakeholder page.
- `flows:` one entry per data flow; a neighbour may have several, in one or both directions. Example entry: `{ data: <payload>, direction: inbound, format: <protocol / format, if known>, trigger: <who initiates & when, optional>, label: <one or two words for the diagram edge, optional> }`
- A neighbour with flows in BOTH directions draws ONE line on the projected diagram, labelled with the `label:` values in the order written (duplicates collapse); both directions are spelled out in the flow table beneath it. Omit `label:` and the edge falls back to a clipped `data`.
- `tier:` optional: supply | support | demand | core-operations — band of the source context diagram this node came from
- `short-title:` optional: SHORT label for the projected diagram's node (`partner` is a sentence and would swamp it). Empty -> `title`.
- `flows:` one entry per data flow; a neighbour may have several and/or both directions
