---
type: metamodel
construct: type
name: quality-requirement
aliases: [type-quality-requirement, QR]
prefix: QR
folder: wiki/quality-requirements
label: Quality requirement
translations: {de: Qualitätsanforderung}
lifecycle: content
fields:
  - {name: dimensions, kind: list, values: [reliable, flexible, maintainable, efficient, usable, safe, secure, suitable, operable], doc: "Q42 dimensions, one or more"}
  - {name: priority, kind: enum, values: [must, should, could, wont], doc: "MoSCoW"}
  - {name: testable, kind: bool, doc: "true once the measure is verifiable; false ⇒ inspect raises an Issue"}
anchors: [MoSCoW, req42, Q42]
---

# Type: quality requirement

req42 section 06: one or more [[Q42]] dimensions plus a Q42 quality scenario
([quality.arc42.org](https://quality.arc42.org)) (source, stimulus,
environment, response, measure). Shared with arc42 (commons section C2).

arc42's *quality goals* (section 1.2) are not a separate concept here: a quality
goal is a quality requirement, and the most important ones are those with the
highest `priority`.

The dimensions are Q42's nine: reliable, flexible, maintainable, efficient,
usable, safe, secure, suitable, operable. They overlap by design, so a
requirement carries every dimension it touches. ISO 25010's single attribute in
a strict hierarchy is not used.

## Writing a page

- Title: the required quality, as a noun phrase, e.g. "Fast search while typing".
- `dimensions:` Q42, one or more: reliable | flexible | maintainable | efficient | usable | safe | secure | suitable | operable
- `priority:` [[MoSCoW]]: must | should | could | wont
- `testable:` true once the measure is verifiable
