---
type: metamodel
construct: framework
name: arc42
aliases: [fw-arc42]
links:
  site: https://arc42.org
  docs: https://docs.arc42.org
  examples: https://arc42.org/examples
  template: https://github.com/arc42/arc42-template
  faq: https://faq.arc42.org
sections:
  - {id: A1, title: "Solution Strategy", translations: {de: "Lösungsstrategie"}, types: [solution-strategy], docs: ["https://docs.arc42.org/section-4/"]}
  - {id: A2, title: "Building Block View", translations: {de: "Bausteinsicht"}, types: [building-block], docs: ["https://docs.arc42.org/section-5/"]}
  - {id: A3, title: "Deployment View", translations: {de: "Verteilungssicht"}, types: [deployment-node], projections: [deployment-diagram], docs: ["https://docs.arc42.org/section-7/"]}
  - {id: A4, title: "Runtime View", translations: {de: "Laufzeitsicht"}, types: [runtime-scenario], docs: ["https://docs.arc42.org/section-6/"]}
  - {id: A5, title: "Crosscutting Concepts", translations: {de: "Querschnittliche Konzepte"}, types: [crosscutting-concept], docs: ["https://docs.arc42.org/section-8/"]}
---

# Framework: arc42

The architecture cabinet: A1 [[type.solution-strategy]], A2 [[type.building-block]],
A3 [[type.deployment-node]], A4 [[type.runtime-scenario]], A5
[[type.crosscutting-concept]]. Section 9 (decisions) lives in commons C6.
