---
type: metamodel
construct: stereotype
name: objective
extends: goal
fields:
  - {name: parent, kind: link-list, relation: parent, doc: "usually the vision"}
  - {name: metric, kind: scalar, doc: "the single PAM indicator"}
  - {name: baseline, kind: scalar}
  - {name: target, kind: scalar}
  - {name: horizon, kind: scalar, doc: "empty → PAM, filled → SMART-ready"}
rules:
  - "parent is not empty"
anchors: [PAM, SMART]
---

# Stereotype: objective

A sub-goal under the vision, framed with [[PAM]]. A filled `horizon` promotes
the frame to [[SMART]].

## Writing an objective

- Purpose is the outcome sought, not an activity.
- Advantage says for whom (`beneficiary:`) and what concrete benefit: the
  "so what?".
- `metric:` is one indicator. `baseline:` stays empty until it is measured or
  estimated. `target:` is the target value, e.g. "≤ 50%" or "< 15 min".
- `horizon:` is the time horizon, e.g. "from season 2027".
