# Robotelos profile for Diagram Design

Based on [diagram-design](https://github.com/cathrynlavery/diagram-design) ([`style-guide.md`](https://github.com/cathrynlavery/diagram-design/blob/main/skills/diagram-design/references/style-guide.md)). Hugo site diagrams use the **`dd`** partial convention under `layouts/_partials/diagrams/`.

## Semantic tokens (dark — matches Docsy `data-bs-theme="dark"`)

| Role | Hex / value | Use |
|------|-------------|-----|
| `paper` | `#171717` | Diagram canvas |
| `paper-2` | `#1f1f1f` | Node fill |
| `ink` | `#fafafa` | Primary labels |
| `muted` | `#a1a1aa` | Sublabels |
| `soft` | `#71717a` | Zone eyebrows, arrow labels |
| `rule` | `rgba(250,250,250,0.12)` | Hairlines |
| `accent` | `#22d3ee` | **1–2 focal nodes** per diagram (gateway, Postgres) |
| `accent-tint` | `rgba(6,182,212,0.12)` | Focal fill |
| `link` | `#67e8f9` | Client → API strokes |

## Rules (from skill)

- Target **≤9 nodes**; split if denser.
- **Orthogonal** connectors; straight lines only when x or y align.
- Draw **zones → arrows → nodes** (z-order).
- One **accent** focal where the reader should look.

## Diagrams using this profile

| Partial | Type |
|---------|------|
| `platform-overview.html` | Architecture + zones |
| `control-plane-stack.html` | Layer stack |
| `ownership.html` | Architecture (3 owners) |
| `architecture.html` | Gateway conversation path |
| `story-arc.html` | Steps |
| `exploded-platform.html` | **Exploded axonometric** (type-exploded): K8s → control → data → agents |

Exploded diagrams follow [`type-exploded.md`](https://github.com/cathrynlavery/diagram-design/blob/main/skills/diagram-design/references/type-exploded.md): 2:1 dimetric projection, vertical explode axis, label column with leaders, one accent focal layer (**data plane** on the home stack).

Regenerate geometry: `python3 scripts/build-exploded-platform.py` (see `site/scripts/`).

## Documentation diagrams

`scripts/build-docs-diagrams.py` writes these partials: `agent-lifecycle`, `deployment-flow`, `fleet-sync-loop`, `server-roles`, `approval-anatomy`, `problem-answer`, `story-arc`, `approval-flow`, `command-flow`, `fanout`, `execution-states`, `gateway-topology`, `goal-to-tasks`, `protocol-flow`, `reconnect-flow`, `robotics-analogy`, `promotion-gate`, `canary-steps` and `security-boundaries`. They follow the rules above. The script checks that every label fits its node.
