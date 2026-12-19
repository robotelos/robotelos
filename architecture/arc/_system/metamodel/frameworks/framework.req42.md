---
type: metamodel
construct: framework
name: req42
aliases: [fw-req42]
links:
  site: https://req42.de/en
  overview: https://req42.de/en/req42-at-a-glance
  docs: https://docs.req42.de/category_a/   # tips per section, anchors #1 to #12
  template: https://github.com/Hruschka/req42-framework
  download: https://req42.de/en/download
sections:
  - {id: R1, number: "01", title: "Vision & Goals", translations: {de: "Visionen und Ziele"}, types: [goal], docs: ["https://docs.req42.de/category_a/#1"]}
  - {id: R2, number: "04", title: "Functional Requirements", translations: {de: "Funktionale Anforderungen"}, types: [functional-requirement], note: "called Product Backlog until the 2026 edition", docs: ["https://docs.req42.de/category_a/#4"]}
  - {id: R3, number: "05", title: "Supporting Models", translations: {de: "Modelle zur Unterstützung"}, types: [diagram], projections: [entity-diagram], docs: ["https://docs.req42.de/category_a/#5"]}
  - {id: R4, number: "09", title: "Resources & Team(s)", translations: {de: "Ressourcen und Team(s)"}, types: [resource], note: "includes req42 section 10, Team Structure", docs: ["https://docs.req42.de/category_a/#9", "https://docs.req42.de/category_a/#10"]}
  - {id: R5, number: "11", title: "Roadmap", translations: {de: "Roadmaps"}, types: [roadmap-entry], docs: ["https://docs.req42.de/category_a/#11"]}
---

# Framework: req42

The requirements cabinet (Hruschka & Meuten, CC BY-SA 4.0; umbrella anchor
[[req42]]). Its sections 03, 06, 07, 08 and 12 are shared with arc42 and live in
[[framework.commons]]; the five here are req42-only. R4 (Resources & Teams)
covers sections 09 and 10. R5 (Roadmap) covers section 11.
R2 and arc42's A2 hold the central section of each side.
