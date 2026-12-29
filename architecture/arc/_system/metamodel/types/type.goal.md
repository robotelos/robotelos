---
type: metamodel
construct: type
name: goal
aliases: [type-goal, GOAL]
prefix: GOAL
folder: wiki/goals
label: Goal
translations: {de: Ziel}
lifecycle: content
fields:
  - {name: stereotype, kind: enum, values: [vision, objective], required: true, doc: "vision = the one roof; objective = a PAM sub-goal"}
  - {name: beneficiary, kind: link-list, relation: beneficiary, doc: "who gets the benefit (PAM Advantage)"}
  - {name: short-title, kind: scalar, doc: "label for diagram nodes; empty = title"}
anchors: [PAM, SMART, req42]
---

# Type: goal

req42 section 01. Every goal is a [[stereotype.goal.vision|vision]] or an
[[stereotype.goal.objective|objective]]: exactly one vision per wiki, any
number of objectives hanging under it via [[relation.parent]]. Framed with
[[PAM]] first; a filled `horizon` promotes the frame to [[SMART]]. This page
holds what both share: the beneficiaries, a short title, and the Impact
section at the end of the page. The stereotype pages add their own fields,
rules and body.

"Ziele sind Anforderungen": goals are the requirements that should stay stable
for their period. Goals are the goal space (why), not the solution space
(how); FR, QR and CON carry the latter.

## Writing a page

- Title: a noun phrase with a clear outcome, e.g. "Real-time transparency for
  families".
- `beneficiary:` names the stakeholders who get the benefit. Further affected
  stakeholders go under `related:`.
- `short-title:` is optional. Use it when the goal tree or the goal/epic map
  is too tight for the full title.
- The Impact section's "Served by" is projected from the `goal:` field of FRs.
  Never maintain it by hand.
