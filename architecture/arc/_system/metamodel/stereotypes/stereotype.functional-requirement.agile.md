---
type: metamodel
construct: stereotype
name: agile
aliases: [Agile]
title: Agile
summary: "Planning units for a team: epics and features name an outcome, stories are user stories with acceptance criteria. The default stereotype when nothing else is chosen."
extends: functional-requirement
levels: [epic, feature, story]
implementable-levels: [story]
delivery-states: [implemented, outdated, removed]
fields: []
anchors:
  - user-story-format
  - {name: INVEST, levels: [story]}
  - {name: acceptance-criteria, levels: [story]}
---

# Stereotype: Agile

Planning units for a team: epics and features name an outcome, stories are user stories with acceptance criteria. The default stereotype when nothing else is chosen.

## Writing a page

- Title: epics and features as nouns, stories as verb phrases, e.g. "Story map" (feature), "Rank the backlog" (story).

Title grammar (convention A, [[story-mapping]]): epic/feature = noun phrase naming an outcome ("Season Preparation"); story = verb + object ("Cancel Entity"). The story map is a projection over these pages.

History is optional and always last: provenance and reframing notes as blockquotes. Leave the heading out if there is nothing to record.
