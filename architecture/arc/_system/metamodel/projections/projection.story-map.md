---
type: metamodel
construct: projection
name: story-map
aliases: [proj-story-map]
reads:
  - {type: functional-requirement, fields: [stereotype, level, parent, order, priority, lane]}
  - {type: roadmap-entry, fields: [kind, release-key, target-date, targets]}
output: table
anchor: story-mapping
---

# Projection: story map

Patton's 2-D map over Agile FRs: backbone = epics in `order`, ribs = features
and stories by `priority`. Swim-lanes follow explicitly marked releases in
[[type.roadmap-entry|R5 (Roadmap)]], ordered by delivery period start with open
timing and then unplanned work last. A split FR shown in the view appears in
each assigned release with its slice labels. Fully derivable from the fields
above, so it is never hand-authored ([[story-mapping]]). Other stereotypes remain
in the unified FR list and are not forced into this projection. One exception: a
sea- or fish-level use case that Agile features or stories name as `parent:`
appears as a root beside the epics, with those children under it.
