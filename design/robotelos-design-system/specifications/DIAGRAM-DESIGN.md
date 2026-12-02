# Diagram Design integration

Reference: https://github.com/cathrynlavery/diagram-design (MIT-licensed upstream). Install into your coding agent if desired:

```sh
npx skills add cathrynlavery/diagram-design
```

Use its editorial approach: explicit layout, restrained hierarchy, sparse focal accent, no shadows, 4px grid, accessible standalone HTML/SVG, offline font stacks, light/dark variants. The supplied vectors are original SVG implementations inspired by the public guidance, not output from an installed upstream skill. No upstream code is bundled.

To brand the skill, preserve its upstream style guide structure and replace corresponding role values with the following mapping. Ask the agent to apply the mapping to its installed references/style-guide.md (or use supported onboarding); do not overwrite the full upstream guide with this abbreviated mapping. Keep the skill's verification and export procedures. Use system font mode for offline diagrams.

| Semantic role | Light | Dark |
|---|---|---|
| paper | `#F4F5F9` | `#0B1020` |
| paper-2 | `#FFFFFF` | `#171D32` |
| ink | `#0B1020` | `#FFFFFF` |
| ink-strong | `#FFFFFF` | `#0B1020` |
| muted | `#475569` | `#B5BED2` |
| soft | `#526178` | `#A8B3CB` |
| rule | `#CBD5E1` | `#303A51` |
| rule-solid | `#94A3B8` | `#64748B` |
| accent | `#5144B8` | `#A5B4FC` |
| accent-tint | `#EEECFC` | `#24264A` |
| link | `#5144B8` | `#A5B4FC` |
| success | `#087F73` | `#14B8A6` |
| danger | `#B42339` | `#FDA4AF` |
| border | `#64748B` | `#64748B` |

Typography: Geist/Inter for headings and human-readable nodes; Geist Mono for technical identifiers. Use 16–20px node names, 13–15px sublabels in a 960px marketing artboard; simplify labels rather than shrinking. Use a single violet/periwinkle focal accent; teal is only a semantic success signal. Check contrast for all actual surface/text pairs, and use visible labels or icons for status.

Recommended diagrams: layer stack for platform, swimlane/timeline for independent lifecycles, architecture for shared interaction state, tree/flow for goal planning, deployment for runtime fleets. For fast-changing internal architecture, keep Mermaid or other semantic sources alongside the publication SVG if useful. The provided SVG is editable geometry, not a semantic graph model.

## On the website

Three diagram types from the upstream grammar are implemented as original code in `site/`:

| Type | Where | Source |
|---|---|---|
| Exploded axonometric | Homepage hero | `site/scripts/build-exploded-hero.py` writes `site/layouts/_partials/diagrams/exploded-robotelos.html`. Change the parts in the script and rerun it from `site/` |
| Venn | Homepage, "Why Robotelos exists" | `site/layouts/_partials/diagrams/venn-robotelos.html` |
| Steps | Homepage platform section, developers quickstart | `site/layouts/partials/marketing/steps.html`, icons in `step-icon.html` |

The exploded view opens once on page load and stays still when the reader prefers reduced motion. On screens narrower than 600px it shows the part names without sublabels, so the text stays readable.

The illustration SVGs no longer carry their own title and footnote: the page heading names the figure. Run `node site/scripts/strip-figure-chrome.mjs <file.svg>...` on a new illustration before publishing it, then copy it to `site/static/design/illustrations/`.
