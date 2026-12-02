# Robotelos Design System v0.2

Open `index.html` after extracting the ZIP. It works offline and includes a light/dark switch and a simulated interaction demo. `brand/` contains transparent SVG marks and outlined lockups. `illustrations/` contains seven original vector illustration families, each in light and dark variants. `tokens/` contains DTCG-style JSON tokens and CSS variables. `specifications/` contains a concise website creative brief and a diagram-design integration mapping.

## For a coding agent
Use the logo SVGs directly, import tokens/robotelos.css or map the semantic values to your existing theme, and adopt the illustrated narrative in specifications/WEBSITE-DESIGN.md. Import vectors into Penpot, Figma or Inkscape to edit. For future diagrams use specifications/DIAGRAM-DESIGN.md and optionally install the upstream skill. Do not rerun market research. Verify implementation and product claims before publishing.

## Scope
This is a proposed design system, not a completed production website or native Figma/Penpot library. The diagrams illustrate intended architecture, and the demo is a local simulation. Logo and naming are not trademark-validated. Fonts are not bundled; SVG logos use outlined text and all other assets use local font fallbacks. No network calls are needed for the preview. The upstream diagram-design skill was consulted, not installed or executed.

## Revision 0.2
Labeled the modular platform, separated the Fleet Agent from runtime workers, expanded the control and data plane architecture, added a fleet reconciliation sequence and clarified bidirectional multi-client communication. See `specifications/FLEET-ARCHITECTURE.md` for diagram semantics and proposed contracts.


## v0.3 — Content storytelling

Added nine story illustration families (18 editable SVGs), including an internal persona journey map and eight public narrative/solution diagrams. See `specifications/CONTENT-STORY-DIAGRAMS.md` and the new gallery in `index.html`.
