# ADR 0067: The specification templates ship with the CLI under CC BY-SA 4.0

- **Status:** Accepted, 2026-12-30 (robotelos/robotelos#1125). Decided by the owner.
- **Date:** 2026-12-30
- **Scope:** The templates, the metamodel and the method anchors that `robotelos-arc` carries for other repositories.
  - Out of scope: the licence of Robotelos itself, which stays Apache-2.0, and the issue templates, which are Robotelos's own.

## In short

**Problem.** A repository without its own specification cannot write a first page, because the templates exist only in this repository. They come from Systems42 and are licensed CC BY-SA 4.0, while Robotelos is Apache-2.0.

**Options.**

- Carry them in the CLI and keep their licence (chosen)
- Carry only the issue templates and leave specification pages out
- Write own templates under Apache-2.0

**Decision.** The CLI carries the Systems42 files unchanged in licence. The release archive and every repository that receives them also get the licence text and the attribution.

## Decision

1. The files under `architecture/arc/_system` are embedded in `robotelos-arc` and stay CC BY-SA 4.0.
2. The `robotelos-tools` archive holds the licence text and the notice under `third-party/systems42/`.
3. Every command that writes these files into a repository writes the licence text and the notice beside them.
4. This is about content, not code. The list of licences allowed for dependencies in `scripts/dependency-licenses.ps1` does not change.

## Consequences

- The binary and the archive hold ShareAlike content next to Apache-2.0 code. A changed template is shared under CC BY-SA 4.0.
- Template text that stays in a page a repository writes from a template may fall under the same licence. A repository that cannot accept this writes its own templates in `custom/templates`.
