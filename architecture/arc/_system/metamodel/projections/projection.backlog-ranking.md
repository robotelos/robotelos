---
type: metamodel
construct: projection
name: backlog-ranking
aliases: [proj-backlog-ranking, backlog]
reads:
  - {type: functional-requirement, fields: [stereotype, level, priority, order, parent]}
  - {type: roadmap-entry, fields: [kind, release-key, target-date, targets]}
output: nested-list
anchor: MoSCoW
---

# Projection: backlog ranking

What req42 still calls the Product Backlog: the **ranked, linear** reading of the
hierarchy — by roadmap release, then priority, then order. Order releases by
delivery period start, with open timing and then unplanned work last. Show a
split requirement under the release of each assigned slice and label the slice.
Declared here so that the word
"backlog" has exactly one meaning in this wiki: a view, never a drawer.
