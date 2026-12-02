# Robotelos design system adoption

Canonical visual source: [`design/robotelos-design-system/`](robotelos-design-system/) (**v3**).

Interactive reference: [`robotelos-design-system/index.html`](robotelos-design-system/index.html). Content vs technical illustrations: [`specifications/CONTENT-STORY-DIAGRAMS.md`](robotelos-design-system/specifications/CONTENT-STORY-DIAGRAMS.md).

## Surfaces

| Surface | Token entry | Brand assets |
| --- | --- | --- |
| Marketing site (Hugo) | `site/static/design/robotelos.css` + SCSS | `site/static/design/brand/`, `site/static/design/illustrations/` |
| Management UI (`ui/`) | `ui/styles/robotelos-brand.css` → `design/robotelos-design-system/tokens/robotelos.css` | Same tokens; logos via app static paths as needed |
| Agent interaction (`apps/console/frontend`) | `style.css` brand variables | Wails bundle; align with `robotelos.css` semantics |

Deploy paths stay independent; only **foundations** (tokens, logos, illustration grammar) are shared.

## Illustration placement (v3)

| Page | Story (`story-*`) | Technical |
| --- | --- | --- |
| Home | fragmentation, build-run-connect-operate | Hero platform-architecture; capability grid diagrams |
| Solutions | per CONTENT-STORY-DIAGRAMS | Links to platform/docs only |
| Platform | — | All architecture SVG families |
| Ecosystem | story-open-ecosystem | platform-architecture |
| Enterprise | — | platform-architecture, fleet-reconciliation |
| Docs / tour | — | Inline diagrams + design-system where linked |

Do **not** publish `story-audience-journeys` on the public site (persona planning for IA/CTAs only).

## Milestones

1. **Foundations** — v3 zip in `design/robotelos-design-system/`; mirror `site/static/design/`. **Done (v3).**
2. **Marketing** — Story/technical split per CONTENT-STORY-DIAGRAMS; progressive depth home → platform. **In progress.**
3. **Console shell** — Violet/teal shadcn theme; sidebar and chrome. **In progress.**
4. **Verification** — `cd site && npm run design-review` with Hugo on `http://127.0.0.1:1313`.

## Claims

Do not imply CNCF membership, customer deployments, or production guarantees from story illustrations. Label simulations and roadmap items separately (`badge--verified`, `badge--planned`, fineprint).