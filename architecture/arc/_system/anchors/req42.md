---
type: anchor
title: req42
aliases: [req42, req42-framework]
tags: [anchor, framework, requirements]
applies-to: [whole-vault taxonomy, requirements coverage]
---

# req42

The pragmatic, agile, *just-in-time* framework for requirements documentation and
communication, by **Dr. Peter Hruschka & Markus Meuten** (CC BY-SA 4.0). It is the
**umbrella methodical reference for this vault**: our content types are essentially
req42's sections, and the smaller anchors ([[SMART]], [[PAM]], [[INVEST]],
[[MoSCoW]], [[user-story-format]]) are standards req42 uses *inside* those sections.
Canonical source and full text: <https://github.com/Hruschka/req42-framework>.

Guiding stance (Hruschka): a **"Schrank" (cabinet) of ordered knowledge, not a
document** — drawers are always open; put what you learn in the right one. Key
principles: **"Ziele sind Anforderungen"** (goals are the requirements that shouldn't
keep changing within their period); functional requirements form a **hierarchy
(Epic → Feature → Story)**, *not* a flat backlog, maintained as a [[story-mapping|story map]] — the *backlog* is a ranked projection over that hierarchy, not a drawer;
*"Never work without explicit goals or visions."*

The 12 drawers fall into three groups: **Clean Start** (01 Business Goals · 09 Assets ·
02 Stakeholders · 03 Scope), **main part** (04 Functional Requirements ·
08 Domain Terminology · 06 Quality Requirements · 07 Constraints · 05 Supporting Models), and
**Management** (11 Roadmaps · 10 Teams · 12 Risks & Assumptions).

## The 12 sections → where they live here

req42's own section names are German in origin (Hruschka & Meuten); this anchor uses
the English ones. Their titles in other languages are the `translations:` on the
framework pages in `_system/metamodel/frameworks/`.

| # | req42 section | Home in this vault |
|---|-------------|--------------------|
| 01 | Business Goals | `wiki/goals/` — one type, `stereotype: vision\|objective`; the vision is the roof, objectives hang under it via `parent:`; framed via [[PAM]] (req42's primary notation), promoted to [[SMART]] once a horizon is set |
| 02 | Stakeholders | `wiki/stakeholders/` |
| 03 | Scope | `wiki/context/` (boundary, in/out-of-scope) + `wiki/external-interfaces/` (neighbours) |
| 04 | Functional Requirements (called "Product Backlog" until the 2026 edition) | `wiki/functional-requirements/` — one type with notation-specific `level:` vocabularies; Agile defaults to **Epic → Feature → Story**, Cockburn use cases are FRs too; hierarchy via `parent:` and projected as a [[story-mapping\|story map]]; [[user-story-format]], [[acceptance-criteria]], [[INVEST]], [[MoSCoW]] |
| 05 | Supporting Models | `wiki/diagrams/` (text-syntax diagrams, PlantUML or Mermaid) and [[projection.entity-diagram|entity diagram]] |
| 06 | Quality Requirements | `wiki/quality-requirements/` ([[Q42]] dimensions and quality scenario) |
| 07 | Constraints | `wiki/constraints/` (arc42 categories) |
| 08 | Domain Terminology | `wiki/domain-terms/` (ubiquitous language) |
| 09 | Assets | `wiki/resources/` — R4 (Resources & Teams) |
| 10 | Teams | `wiki/resources/` — teams in R4 (Resources & Teams) |
| 11 | Roadmaps | `wiki/roadmap/` — R5 (Roadmap) |
| 12 | Risks & Assumptions | `wiki/issues/` (`kind: risk`) + `> [!assumption]` flags |

Section 03 has two types, Context and External interface.

## Checklist (audit / grill — coverage lens)
- [ ] Goals are explicit and framed ([[PAM]]/[[SMART]]) — no silent work without goals.
- [ ] Stakeholders, domain terms, constraints and quality requirements each have at least the obvious entries.
- [ ] Functional requirements (stories/features) trace to a goal and a stakeholder.
- [ ] Supporting models exist where a flow/structure is non-trivial; linked both ways.
- [ ] Risks & assumptions are captured as Issues / `[!assumption]`, not left implicit.

A systematically empty block (e.g. no quality requirements at all) → raise an `ISS-NNN`.

> Cite as `[[req42]]`. Adapted under CC BY-SA 4.0 from the req42 framework
> (Hruschka & Meuten); the explanatory framing above is distilled from **Dr. Peter
> Hruschka's req42 chapter** (© author; the original is not shipped with this
> starter; see `_system/anchors/README.md` on the method layer). See the canonical
> source above for the full text.
