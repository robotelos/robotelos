---
type: metamodel
construct: type
name: resource
aliases: [type-resource, RES]
prefix: RES
folder: wiki/resources
label: Resource
translations: {de: Ressource}
lifecycle: content
fields:
  - {name: kind, kind: enum, required: true, values: [budget, time, team, infrastructure, other]}
  - {name: amount, kind: scalar, doc: "a number, paired with unit"}
  - {name: unit, kind: scalar, doc: "the unit of amount, such as EUR, FTE or person-days"}
  - {name: available, kind: map, doc: "optional ISO dates (YYYY-MM-DD) at from and until"}
  - {name: members, kind: link-list, relation: members, doc: "for teams, links to existing stakeholders"}
anchors: [req42]
---

# Type: resource

One page per budget, time window, team, infrastructure item or other resource
available to the project. R4 (Resources & Teams) covers req42 sections 09 and 10.
Rules that narrow the choice of solutions, such as a prohibition on paid
third-party services, belong in [[type.constraint|C3 (Constraints)]].

[req42 Tip A-1-02](https://docs.req42.de/category_a/#1) treats deadlines and
budget limits as constraints in the sense that they bound the project and
distinguishes them from goals. Systems42 follows req42 section 09 by recording
available budgets, time windows and fixed project deadlines in R4.

## Writing a page

- Title: name the resource, e.g. "Team Alpha" or "Budget for the first half of 2027".
- Record a known quantity as a numeric `amount` without separators, e.g. `120000`, paired with a `unit`, e.g. `EUR`.
- Record an availability start or end independently in `available`. For a fixed deadline set `kind: time` and `available.until` to the deadline.
- When quantities or dates are unknown, leave those fields empty and describe what is available in prose.
- On a team page, link its members who are stakeholders under `members`. An empty list is valid for any kind.
